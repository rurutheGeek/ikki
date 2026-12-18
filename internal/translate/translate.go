// Package translate turns English descriptions into Japanese on the server,
// with ZeroPoint-MT-en-ja-0.06B (Apache-2.0, Progmate Inc.), in pure Go.
//
// Nothing here runs unless an administrator turns translation on: the model
// is downloaded only then, loaded only while there is work, and removed when
// translation is turned off again.
package translate

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
)

// Model files, pinned to one revision of the repository and checked by hash.
const (
	modelRepo     = "ZeroPoint-AI/ZeroPoint-MT-en-ja-0.06B-v0.1"
	modelRevision = "2bc30566693915a82fc7699241687eed50cb1e2d"
	modelDirName  = "zeropoint-mt-en-ja-0.06b-v0.1"
)

var modelFiles = []struct {
	name, sha256 string
	size         int64
}{
	{"config.json", "ccc576dc9205520d014eabe79ecf350ccc790c586968ace3c70cf3c0781cd090", 349},
	{"tokenizer_src.json", "bd9e5bf55e851d6128123d9965e2682935a8b0f6f235932d4a7c90a2a059f80e", 1362454},
	{"tgt_pieces.json", "bd948de60201bbd5f82b6bac96ecdbb5f9f8887e5433070bf1bbb6b74122b57d", 208491},
	{"decoder_int8.onnx", "079b1e2dce03e15069f4687d052fffb415335e0c741653fd8b050d69daf34161", 20562902},
	{"encoder_int8.onnx", "4ee2bcd4644588b2e97d830554bcf99993a60aecc40bb2c41a26992b6aac49f0", 49116504},
}

// ModelSource is where the files come from; tests point it elsewhere.
var ModelSource = "https://huggingface.co"

// Engine is a loaded model.
type Engine struct {
	m   *model
	tok *tokenizer
	out *pieces
}

func modelDir(dataDir string) string { return filepath.Join(dataDir, "models", modelDirName) }

// Installed reports whether every model file is present with the right size.
func Installed(dataDir string) bool {
	dir := modelDir(dataDir)
	for _, f := range modelFiles {
		st, err := os.Stat(filepath.Join(dir, f.name))
		if err != nil || st.Size() != f.size {
			return false
		}
	}
	return true
}

// Download fetches the model files that are missing and checks each hash.
func Download(client *http.Client, dataDir string) error {
	dir := modelDir(dataDir)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	for _, f := range modelFiles {
		path := filepath.Join(dir, f.name)
		if st, err := os.Stat(path); err == nil && st.Size() == f.size {
			continue
		}
		url := fmt.Sprintf("%s/%s/resolve/%s/%s", ModelSource, modelRepo, modelRevision, f.name)
		if err := fetch(client, url, path, f.sha256, f.size); err != nil {
			return fmt.Errorf("%s: %w", f.name, err)
		}
	}
	return nil
}

func fetch(client *http.Client, url, path, want string, size int64) error {
	resp, err := client.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download: %s", resp.Status)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".part-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(resp.Body, size+1))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if n != size || hex.EncodeToString(h.Sum(nil)) != want {
		return errors.New("download: file does not match the pinned hash")
	}
	return os.Rename(tmp.Name(), path)
}

// Remove deletes the downloaded model.
func Remove(dataDir string) error {
	return os.RemoveAll(modelDir(dataDir))
}

// Load maps the model into memory. Close it when the work is done.
func Load(dataDir string) (*Engine, error) {
	dir := modelDir(dataDir)
	tok, err := loadTokenizer(filepath.Join(dir, "tokenizer_src.json"))
	if err != nil {
		return nil, err
	}
	out, err := loadPieces(filepath.Join(dir, "tgt_pieces.json"))
	if err != nil {
		return nil, err
	}
	m, err := loadModel(dir)
	if err != nil {
		return nil, err
	}
	return &Engine{m: m, tok: tok, out: out}, nil
}

func (e *Engine) Close() { e.m.close() }

// sentenceEnd splits after ., ! or ? (and closing quotes) followed by space.
var sentenceEnd = regexp.MustCompile(`[.!?…]+["'”’)\]]*\s+`)

// Translate turns an English text into Japanese, sentence by sentence,
// keeping its paragraphs.
func (e *Engine) Translate(text string) string {
	var paras []string
	for _, p := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		p = strings.TrimSpace(p)
		if p == "" {
			if len(paras) > 0 && paras[len(paras)-1] != "" {
				paras = append(paras, "")
			}
			continue
		}
		var b strings.Builder
		for _, s := range splitSentences(p) {
			b.WriteString(e.out.decode(e.m.generate(e.tok.encode(s))))
		}
		paras = append(paras, b.String())
	}
	return strings.TrimSpace(strings.Join(paras, "\n"))
}

func splitSentences(p string) []string {
	var out []string
	last := 0
	for _, loc := range sentenceEnd.FindAllStringIndex(p, -1) {
		if s := strings.TrimSpace(p[last:loc[1]]); s != "" {
			out = append(out, s)
		}
		last = loc[1]
	}
	if s := strings.TrimSpace(p[last:]); s != "" {
		out = append(out, s)
	}
	return out
}

// NeedsTranslation reports whether a text reads as English: mostly Latin
// letters and no Japanese script.
func NeedsTranslation(text string) bool {
	latin, letters := 0, 0
	for _, r := range text {
		switch {
		case unicode.In(r, unicode.Hiragana, unicode.Katakana):
			return false
		case unicode.Is(unicode.Han, r):
			letters++
		case unicode.IsLetter(r):
			letters++
			if r < 0x250 {
				latin++
			}
		}
	}
	return letters > 0 && latin*10 >= letters*8
}
