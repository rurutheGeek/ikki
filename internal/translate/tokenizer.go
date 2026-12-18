package translate

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"regexp"
	"strings"
	"unicode/utf8"
)

// The source side is a SentencePiece Unigram model in the Hugging Face
// tokenizers format: a precompiled normalization map, whitespace collapsing,
// "▁" word prefixes, Viterbi segmentation and byte fallback.

type tokenizer struct {
	norm     *charsmap
	vocab    map[string]int
	scores   []float64
	maxLen   int // longest piece in bytes
	unkID    int
	unkScore float64
	bytes    [256]int // id of <0xNN>, or -1
}

type tokenizerFile struct {
	Normalizer struct {
		Normalizers []struct {
			Type    string `json:"type"`
			Charmap string `json:"precompiled_charsmap"`
		} `json:"normalizers"`
	} `json:"normalizer"`
	Model struct {
		Type        string            `json:"type"`
		UnkID       int               `json:"unk_id"`
		ByteFallbck bool              `json:"byte_fallback"`
		Vocab       []json.RawMessage `json:"vocab"`
	} `json:"model"`
}

func loadTokenizer(path string) (*tokenizer, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var f tokenizerFile
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, err
	}
	if f.Model.Type != "Unigram" || !f.Model.ByteFallbck {
		return nil, fmt.Errorf("translate: unsupported tokenizer %s", f.Model.Type)
	}
	t := &tokenizer{vocab: make(map[string]int, len(f.Model.Vocab)), unkID: f.Model.UnkID}
	for i := range t.bytes {
		t.bytes[i] = -1
	}
	minScore := math.Inf(1)
	for id, raw := range f.Model.Vocab {
		var pair [2]any
		if err := json.Unmarshal(raw, &pair); err != nil {
			return nil, err
		}
		piece, _ := pair[0].(string)
		score, _ := pair[1].(float64)
		t.vocab[piece] = id
		t.scores = append(t.scores, score)
		t.maxLen = max(t.maxLen, len(piece))
		minScore = min(minScore, score)
		var by int
		if n, _ := fmt.Sscanf(piece, "<0x%02X>", &by); n == 1 && len(piece) == 6 {
			t.bytes[by] = id
		}
	}
	t.unkScore = minScore - 10
	for _, n := range f.Normalizer.Normalizers {
		if n.Type == "Precompiled" {
			raw, err := base64.StdEncoding.DecodeString(n.Charmap)
			if err != nil {
				return nil, err
			}
			if t.norm, err = parseCharsmap(raw); err != nil {
				return nil, err
			}
		}
	}
	return t, nil
}

var multiSpace = regexp.MustCompile(` {2,}`)

func (t *tokenizer) encode(text string) []int {
	if t.norm != nil {
		text = t.norm.normalize(text)
	}
	text = strings.TrimSpace(multiSpace.ReplaceAllString(text, " "))
	var ids []int
	for _, w := range strings.Split(text, " ") {
		if w == "" {
			continue
		}
		ids = t.viterbi("▁"+w, ids)
	}
	return ids
}

// viterbi appends the best segmentation of s.
func (t *tokenizer) viterbi(s string, ids []int) []int {
	n := len(s)
	best := make([]float64, n+1)
	from := make([]int, n+1)
	tok := make([]int, n+1)
	for i := 1; i <= n; i++ {
		best[i] = math.Inf(-1)
	}
	for i := 0; i < n; i++ {
		if math.IsInf(best[i], -1) {
			continue
		}
		if !utf8.RuneStart(s[i]) {
			continue
		}
		found := false
		for j := i + 1; j <= n && j-i <= t.maxLen; j++ {
			if j < n && !utf8.RuneStart(s[j]) {
				continue
			}
			id, ok := t.vocab[s[i:j]]
			if !ok {
				continue
			}
			if j-i == runeLen(s[i:]) {
				found = true
			}
			if sc := best[i] + t.scores[id]; sc > best[j] {
				best[j], from[j], tok[j] = sc, i, id
			}
		}
		if !found {
			j := i + runeLen(s[i:])
			if sc := best[i] + t.unkScore; sc > best[j] {
				best[j], from[j], tok[j] = sc, i, -1
			}
		}
	}
	var rev [][2]int // (start, id)
	for j := n; j > 0; j = from[j] {
		rev = append(rev, [2]int{from[j], tok[j]})
	}
	for k := len(rev) - 1; k >= 0; k-- {
		start, id := rev[k][0], rev[k][1]
		if id >= 0 {
			ids = append(ids, id)
			continue
		}
		end := start + runeLen(s[start:])
		for _, b := range []byte(s[start:end]) {
			if t.bytes[b] >= 0 {
				ids = append(ids, t.bytes[b])
			} else {
				ids = append(ids, t.unkID)
			}
		}
	}
	return ids
}

func runeLen(s string) int {
	_, n := utf8.DecodeRuneInString(s)
	return max(n, 1)
}

// charsmap is SentencePiece's precompiled normalization map: a darts-clone
// double-array trie over UTF-8 input whose values point into a blob of
// NUL-terminated replacement strings.
type charsmap struct {
	trie   []uint32
	normed []byte
}

func parseCharsmap(b []byte) (*charsmap, error) {
	if len(b) < 4 {
		return nil, fmt.Errorf("translate: bad charsmap")
	}
	size := int(binary.LittleEndian.Uint32(b))
	if size%4 != 0 || 4+size > len(b) {
		return nil, fmt.Errorf("translate: bad charsmap")
	}
	c := &charsmap{trie: make([]uint32, size/4), normed: b[4+size:]}
	for i := range c.trie {
		c.trie[i] = binary.LittleEndian.Uint32(b[4+4*i:])
	}
	return c, nil
}

func dartsOffset(u uint32) uint32 { return (u >> 10) << ((u & (1 << 9)) >> 6) }
func dartsLabel(u uint32) uint32  { return u & ((1 << 31) | 0xff) }
func dartsLeaf(u uint32) bool     { return (u>>8)&1 == 1 }
func dartsValue(u uint32) uint32  { return u & ((1 << 31) - 1) }

// longest returns the replacement for the longest key that prefixes s.
func (c *charsmap) longest(s string) (string, int, bool) {
	if len(c.trie) == 0 {
		return "", 0, false
	}
	pos := dartsOffset(c.trie[0])
	var val uint32
	n := 0
	for i := 0; i < len(s); i++ {
		ch := uint32(s[i])
		pos ^= ch
		if int(pos) >= len(c.trie) {
			break
		}
		u := c.trie[pos]
		if dartsLabel(u) != ch {
			break
		}
		pos ^= dartsOffset(u)
		if dartsLeaf(u) {
			if int(pos) >= len(c.trie) {
				break
			}
			val, n = dartsValue(c.trie[pos]), i+1
		}
	}
	if n == 0 || int(val) >= len(c.normed) {
		return "", 0, false
	}
	end := int(val)
	for end < len(c.normed) && c.normed[end] != 0 {
		end++
	}
	return string(c.normed[val:end]), n, true
}

func (c *charsmap) normalize(s string) string {
	var b strings.Builder
	for len(s) > 0 {
		if rep, n, ok := c.longest(s); ok {
			b.WriteString(rep)
			s = s[n:]
			continue
		}
		n := runeLen(s)
		b.WriteString(s[:n])
		s = s[n:]
	}
	return b.String()
}

// pieces is the target side: piece text, with byte pieces turned back into
// bytes when decoding.
type pieces struct {
	text []string
	typ  []int
}

const pieceByte = 6

func loadPieces(path string) (*pieces, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var f struct {
		Pieces [][2]any `json:"pieces"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, err
	}
	p := &pieces{}
	for _, x := range f.Pieces {
		s, _ := x[0].(string)
		t, _ := x[1].(float64)
		p.text = append(p.text, s)
		p.typ = append(p.typ, int(t))
	}
	return p, nil
}

func (p *pieces) decode(ids []int) string {
	var raw []byte
	for _, id := range ids {
		if id < 0 || id >= len(p.text) {
			continue
		}
		s := p.text[id]
		if p.typ[id] == pieceByte {
			var by int
			if n, _ := fmt.Sscanf(s, "<0x%02X>", &by); n == 1 {
				raw = append(raw, byte(by))
			}
			continue
		}
		if p.typ[id] != 1 { // control and unknown pieces carry no text
			continue
		}
		raw = append(raw, s...)
	}
	out := strings.ToValidUTF8(string(raw), "\uFFFD")
	return strings.TrimSpace(strings.ReplaceAll(out, "▁", " "))
}
