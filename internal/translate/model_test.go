package translate

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// TestMatchesReference compares tokenization and greedy output with ONNX
// Runtime. It needs the model files, so it only runs when IKKI_TEST_MT_DIR
// points at them and IKKI_TEST_MT_REF at a reference file of
// [{"text", "ids", "out"}] made with the model's own Python example.
func TestMatchesReference(t *testing.T) {
	dir, refPath := os.Getenv("IKKI_TEST_MT_DIR"), os.Getenv("IKKI_TEST_MT_REF")
	if dir == "" || refPath == "" {
		t.Skip("IKKI_TEST_MT_DIR and IKKI_TEST_MT_REF are not set")
	}
	b, err := os.ReadFile(refPath)
	if err != nil {
		t.Fatal(err)
	}
	var ref []struct {
		Text string `json:"text"`
		IDs  []int  `json:"ids"`
		Out  []int  `json:"out"`
	}
	if err := json.Unmarshal(b, &ref); err != nil {
		t.Fatal(err)
	}
	tok, err := loadTokenizer(filepath.Join(dir, "tokenizer_src.json"))
	if err != nil {
		t.Fatal(err)
	}
	pc, err := loadPieces(filepath.Join(dir, "tgt_pieces.json"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := loadModel(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer m.close()
	mismatches := 0
	for _, r := range ref {
		ids := tok.encode(r.Text)
		if !slices.Equal(ids, r.IDs) {
			t.Errorf("tokens of %q\n got %v\nwant %v", r.Text, ids, r.IDs)
			continue
		}
		start := time.Now()
		out := m.generate(ids)
		t.Logf("%v %s", time.Since(start).Round(time.Millisecond), pc.decode(out))
		if !slices.Equal(out, r.Out) {
			// Float rounding can differ from ONNX Runtime; greedy decoding
			// then follows another path. Allow it only late in the output.
			same := 0
			for same < min(len(out), len(r.Out)) && out[same] == r.Out[same] {
				same++
			}
			mismatches++
			t.Logf("differs after %d of %d tokens: %s / %s", same, len(r.Out), pc.decode(out), pc.decode(r.Out))
			if same*2 < len(r.Out) {
				t.Errorf("output of %q differs early", r.Text)
			}
		}
	}
	if mismatches*3 > len(ref) {
		t.Errorf("%d of %d outputs differ from ONNX Runtime", mismatches, len(ref))
	}
}
