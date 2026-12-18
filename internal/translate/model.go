package translate

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sync"
)

// The network of ZeroPoint-MT: a Transformer encoder-decoder with RMSNorm,
// rotary position embeddings, SwiGLU feed-forward blocks and int8 weights.
// The arithmetic follows the int8 ONNX export step by step, including its
// per-tensor dynamic quantization of activations, so the greedy output
// matches ONNX Runtime's.

type config struct {
	SrcVocab  int     `json:"src_vocab"`
	TgtVocab  int     `json:"tgt_vocab"`
	DModel    int     `json:"d_model"`
	Heads     int     `json:"heads"`
	EncLayers int     `json:"enc_layers"`
	DecLayers int     `json:"dec_layers"`
	FFN       int     `json:"ffn"`
	RopeTheta float64 `json:"rope_theta"`
	MaxPos    int     `json:"max_pos"`
	BOS       int     `json:"bos"`
	EOS       int     `json:"eos"`
	MaxSrcLen int     `json:"max_src_len"`
	FFNType   string  `json:"ffn_type"`
	Direction string  `json:"direction"`
}

type encLayer struct {
	n1, n2  []float32
	qkv, o  *linear
	w13, w2 *linear
}

type decLayer struct {
	n1, n2, n3     []float32
	qkv, o         *linear
	crossQ, crossO *linear
	w13, w2        *linear
}

type model struct {
	cfg      config
	srcEmb   *embedding
	tgtEmb   *embedding
	enc      []encLayer
	encNorm  []float32
	crossKV  []*linear // one per decoder layer, [d, 2d]
	dec      []decLayer
	decNorm  []float32
	lmHead   *linear
	cos, sin []float32 // [maxPos][headDim]
	unmap    []func() error
}

const normEps = 1e-6

func loadModel(dir string) (*model, error) {
	b, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil {
		return nil, err
	}
	m := &model{}
	if err := json.Unmarshal(b, &m.cfg); err != nil {
		return nil, err
	}
	c := m.cfg
	if c.Direction != "en_ja" || c.FFNType != "swiglu" || c.DModel == 0 || c.Heads == 0 || c.DModel%c.Heads != 0 {
		return nil, fmt.Errorf("translate: unsupported model config")
	}
	ok := false
	defer func() {
		if !ok {
			m.close()
		}
	}()
	enc, err := m.open(filepath.Join(dir, "encoder_int8.onnx"))
	if err != nil {
		return nil, err
	}
	dec, err := m.open(filepath.Join(dir, "decoder_int8.onnx"))
	if err != nil {
		return nil, err
	}
	d, f := c.DModel, c.FFN
	if m.srcEmb, err = enc.embedding("m.src_emb", c.SrcVocab, d); err != nil {
		return nil, err
	}
	if m.tgtEmb, err = dec.embedding("m.tgt_emb", c.TgtVocab, d); err != nil {
		return nil, err
	}
	for i := 0; i < c.EncLayers; i++ {
		p := fmt.Sprintf("enc.%d/", i)
		var l encLayer
		if l.n1, err = enc.floats(fmt.Sprintf("m.enc.%d.n1.weight", i), d); err != nil {
			return nil, err
		}
		if l.n2, err = enc.floats(fmt.Sprintf("m.enc.%d.n2.weight", i), d); err != nil {
			return nil, err
		}
		if l.qkv, err = enc.linear(p+"attn/qkv", d, 3*d); err != nil {
			return nil, err
		}
		if l.o, err = enc.linear(p+"attn/o", d, d); err != nil {
			return nil, err
		}
		if l.w13, err = enc.linear(p+"ffn/w13", d, 2*f); err != nil {
			return nil, err
		}
		if l.w2, err = enc.linear(p+"ffn/w2", f, d); err != nil {
			return nil, err
		}
		m.enc = append(m.enc, l)
	}
	if m.encNorm, err = enc.floats("m.enc_norm.weight", d); err != nil {
		return nil, err
	}
	for i := 0; i < c.DecLayers; i++ {
		role := "kv"
		if i > 0 {
			role = fmt.Sprintf("kv_%d", i)
		}
		kv, err := enc.linear(role, d, 2*d)
		if err != nil {
			return nil, err
		}
		m.crossKV = append(m.crossKV, kv)

		p := fmt.Sprintf("dec.%d/", i)
		var l decLayer
		for j, dst := range []*[]float32{&l.n1, &l.n2, &l.n3} {
			if *dst, err = dec.floats(fmt.Sprintf("m.dec.%d.n%d.weight", i, j+1), d); err != nil {
				return nil, err
			}
		}
		for _, x := range []struct {
			dst     **linear
			role    string
			in, out int
		}{
			{&l.qkv, "self_attn/qkv", d, 3 * d}, {&l.o, "self_attn/o", d, d},
			{&l.crossQ, "cross/q", d, d}, {&l.crossO, "cross/o", d, d},
			{&l.w13, "ffn/w13", d, 2 * f}, {&l.w2, "ffn/w2", f, d},
		} {
			if *x.dst, err = dec.linear(p+x.role, x.in, x.out); err != nil {
				return nil, err
			}
		}
		m.dec = append(m.dec, l)
	}
	if m.decNorm, err = dec.floats("m.dec_norm.weight", d); err != nil {
		return nil, err
	}
	if m.lmHead, err = dec.linear("lm_head", d, c.TgtVocab); err != nil {
		return nil, err
	}
	m.rope()
	ok = true
	return m, nil
}

func (m *model) open(path string) (*onnxGraph, error) {
	data, unmap, err := mapFile(path)
	if err != nil {
		return nil, err
	}
	m.unmap = append(m.unmap, unmap)
	return parseONNX(data)
}

func (m *model) close() {
	for _, u := range m.unmap {
		_ = u()
	}
	m.unmap = nil
}

func (m *model) rope() {
	hd := m.cfg.DModel / m.cfg.Heads
	half := hd / 2
	m.cos = make([]float32, m.cfg.MaxPos*hd)
	m.sin = make([]float32, m.cfg.MaxPos*hd)
	for p := 0; p < m.cfg.MaxPos; p++ {
		for i := 0; i < half; i++ {
			inv := float32(1 / math.Pow(m.cfg.RopeTheta, float64(2*i)/float64(hd)))
			a := float64(float32(p) * inv)
			c, s := float32(math.Cos(a)), float32(math.Sin(a))
			m.cos[p*hd+i], m.cos[p*hd+half+i] = c, c
			m.sin[p*hd+i], m.sin[p*hd+half+i] = s, s
		}
	}
}

// --- arithmetic -------------------------------------------------------

// rmsNorm writes w * x / sqrt(mean(x^2) + eps) for each row of x.
func rmsNorm(x []float32, w []float32, dst []float32) {
	d := len(w)
	for r := 0; r+d <= len(x); r += d {
		row := x[r : r+d]
		var ss float32
		for _, v := range row {
			ss += v * v
		}
		inv := 1 / float32(math.Sqrt(float64(ss/float32(d)+normEps)))
		for i, v := range row {
			dst[r+i] = w[i] * (v * inv)
		}
	}
}

// quantize is ONNX DynamicQuantizeLinear: per-tensor uint8 with a zero point.
func quantize(x []float32, dst []uint8) (scale float32, zp int32) {
	lo, hi := float32(0), float32(0)
	for _, v := range x {
		lo = min(lo, v)
		hi = max(hi, v)
	}
	scale = (hi - lo) / 255
	if scale != 0 {
		z := math.RoundToEven(float64(-lo / scale))
		zp = int32(min(max(z, 0), 255))
	}
	for i, v := range x {
		var q float64
		if scale != 0 {
			q = math.RoundToEven(float64(v/scale)) + float64(zp)
		} else {
			q = float64(zp)
		}
		dst[i] = uint8(min(max(q, 0), 255))
	}
	return scale, zp
}

var workers = max(1, min(runtime.NumCPU(), 4))

// apply computes y = x·W for rows×in activations x, through the int8 path.
func (l *linear) apply(x []float32, rows int, y []float32, qbuf []uint8) {
	q := qbuf[:rows*l.in]
	sa, za := quantize(x[:rows*l.in], q)
	chunk := (l.out + workers - 1) / workers
	chunk = (chunk + 63) &^ 63
	var wg sync.WaitGroup
	for j0 := 0; j0 < l.out; j0 += chunk {
		j1 := min(j0+chunk, l.out)
		wg.Add(1)
		go func(j0, j1 int) {
			defer wg.Done()
			acc := make([]int32, j1-j0)
			for r := 0; r < rows; r++ {
				clear(acc)
				qr := q[r*l.in : (r+1)*l.in]
				for k, a := range qr {
					if a == 0 {
						continue
					}
					av := int32(a)
					w := l.w[k*l.out+j0 : k*l.out+j1]
					acc := acc[:len(w)]
					for j, b := range w {
						acc[j] += av * int32(b)
					}
				}
				out := y[r*l.out+j0 : r*l.out+j1]
				for j := range out {
					v := acc[j] - za*l.colSum[j0+j]
					out[j] = float32(v) * (sa * l.scale[j0+j])
				}
			}
		}(j0, j1)
	}
	wg.Wait()
}

func (m *model) applyRope(x []float32, pos int) {
	hd := m.cfg.DModel / m.cfg.Heads
	half := hd / 2
	c, s := m.cos[pos*hd:(pos+1)*hd], m.sin[pos*hd:(pos+1)*hd]
	var rot [256]float32
	r := rot[:hd]
	for i := 0; i < half; i++ {
		r[i] = -x[half+i]
		r[half+i] = x[i]
	}
	for i := range x[:hd] {
		x[i] = x[i]*c[i] + r[i]*s[i]
	}
}

// attend computes softmax(q·Kᵀ)·V for one head. q and the rows of k are
// already scaled; k and v hold n rows of headDim at the given stride.
func attend(q []float32, k, v []float32, n, stride, off int, out []float32, scores []float32) {
	hd := len(q)
	mx := float32(math.Inf(-1))
	for t := 0; t < n; t++ {
		kr := k[t*stride+off : t*stride+off+hd]
		var s float32
		for i, a := range q {
			s += a * kr[i]
		}
		scores[t] = s
		mx = max(mx, s)
	}
	var sum float32
	for t := 0; t < n; t++ {
		e := float32(math.Exp(float64(scores[t] - mx)))
		scores[t] = e
		sum += e
	}
	clear(out[:hd])
	for t := 0; t < n; t++ {
		p := scores[t] / sum
		vr := v[t*stride+off : t*stride+off+hd]
		for i := range out[:hd] {
			out[i] += p * vr[i]
		}
	}
}

func silu(x float32) float32 { return x / (1 + float32(math.Exp(float64(-x)))) }

// encode runs the encoder and returns the cross-attention keys and values
// for each decoder layer, each [T][d] with heads side by side.
func (m *model) encode(ids []int) (ks, vs [][]float32) {
	c := m.cfg
	d, hd, T := c.DModel, c.DModel/c.Heads, len(ids)
	qscale := float32(math.Sqrt(1 / math.Sqrt(float64(hd))))
	x := make([]float32, T*d)
	for t, id := range ids {
		m.srcEmb.row(id, x[t*d:(t+1)*d])
	}
	h := make([]float32, T*d)
	qkv := make([]float32, T*3*d)
	att := make([]float32, T*d)
	o := make([]float32, T*d)
	g := make([]float32, T*2*c.FFN)
	ff := make([]float32, T*c.FFN)
	qb := make([]uint8, T*max(2*c.FFN, 3*d))
	scores := make([]float32, T)
	for _, l := range m.enc {
		rmsNorm(x, l.n1, h)
		l.qkv.apply(h, T, qkv, qb)
		for t := 0; t < T; t++ {
			row := qkv[t*3*d : (t+1)*3*d]
			for hh := 0; hh < c.Heads; hh++ {
				q, k := row[hh*hd:(hh+1)*hd], row[d+hh*hd:d+(hh+1)*hd]
				m.applyRope(q, t)
				m.applyRope(k, t)
				for i := range q {
					q[i] *= qscale
					k[i] *= qscale
				}
			}
		}
		for t := 0; t < T; t++ {
			for hh := 0; hh < c.Heads; hh++ {
				q := qkv[t*3*d+hh*hd : t*3*d+(hh+1)*hd]
				attend(q, qkv, qkv[d:], T, 3*d, d+hh*hd, att[t*d+hh*hd:t*d+(hh+1)*hd], scores)
			}
		}
		l.o.apply(att, T, o, qb)
		for i := range x {
			x[i] += o[i]
		}
		rmsNorm(x, l.n2, h)
		l.w13.apply(h, T, g, qb)
		m.swiglu(g, ff, T)
		l.w2.apply(ff, T, o, qb)
		for i := range x {
			x[i] += o[i]
		}
	}
	rmsNorm(x, m.encNorm, h)
	kv := make([]float32, T*2*d)
	for _, p := range m.crossKV {
		p.apply(h, T, kv, qb)
		k := make([]float32, T*d)
		v := make([]float32, T*d)
		for t := 0; t < T; t++ {
			copy(k[t*d:(t+1)*d], kv[t*2*d:t*2*d+d])
			copy(v[t*d:(t+1)*d], kv[t*2*d+d:(t+1)*2*d])
			for i := range k[t*d : (t+1)*d] {
				k[t*d+i] *= qscale
			}
		}
		ks, vs = append(ks, k), append(vs, v)
	}
	return ks, vs
}

func (m *model) swiglu(g, dst []float32, rows int) {
	f := m.cfg.FFN
	for r := 0; r < rows; r++ {
		gr := g[r*2*f : (r+1)*2*f]
		for i := 0; i < f; i++ {
			dst[r*f+i] = silu(gr[i]) * gr[f+i]
		}
	}
}

// decoder holds the state of one greedy decoding run.
type decoder struct {
	m                                           *model
	ks, vs                                      [][]float32 // cross attention, per layer
	srcLen                                      int
	selfK                                       [][]float32 // per layer, grows by d per step
	selfV                                       [][]float32
	x, h, qkv, att, o, q, g, ff, logits, scores []float32
	qb                                          []uint8
}

func (m *model) newDecoder(ks, vs [][]float32, srcLen, maxSteps int) *decoder {
	c := m.cfg
	d := c.DModel
	dc := &decoder{m: m, ks: ks, vs: vs, srcLen: srcLen,
		x: make([]float32, d), h: make([]float32, d), qkv: make([]float32, 3*d),
		att: make([]float32, d), o: make([]float32, d), q: make([]float32, d),
		g: make([]float32, 2*c.FFN), ff: make([]float32, c.FFN), logits: make([]float32, c.TgtVocab),
		scores: make([]float32, max(srcLen, maxSteps+1)),
		qb:     make([]uint8, max(2*c.FFN, 3*d, c.TgtVocab))}
	for range m.dec {
		dc.selfK = append(dc.selfK, make([]float32, 0, maxSteps*d))
		dc.selfV = append(dc.selfV, make([]float32, 0, maxSteps*d))
	}
	return dc
}

// step feeds one target token and returns the most likely next token.
func (dc *decoder) step(tok int) int {
	m := dc.m
	c := m.cfg
	d, hd := c.DModel, c.DModel/c.Heads
	qscale := float32(math.Sqrt(1 / math.Sqrt(float64(hd))))
	pos := len(dc.selfK[0]) / d
	m.tgtEmb.row(tok, dc.x)
	for li, l := range m.dec {
		rmsNorm(dc.x, l.n1, dc.h)
		l.qkv.apply(dc.h, 1, dc.qkv, dc.qb)
		q, k, v := dc.qkv[:d], dc.qkv[d:2*d], dc.qkv[2*d:]
		for hh := 0; hh < c.Heads; hh++ {
			qh, kh := q[hh*hd:(hh+1)*hd], k[hh*hd:(hh+1)*hd]
			m.applyRope(qh, pos)
			m.applyRope(kh, pos)
			for i := range qh {
				qh[i] *= qscale
				kh[i] *= qscale
			}
		}
		dc.selfK[li] = append(dc.selfK[li], k...)
		dc.selfV[li] = append(dc.selfV[li], v...)
		n := pos + 1
		for hh := 0; hh < c.Heads; hh++ {
			attend(q[hh*hd:(hh+1)*hd], dc.selfK[li], dc.selfV[li], n, d, hh*hd, dc.att[hh*hd:(hh+1)*hd], dc.scores)
		}
		l.o.apply(dc.att, 1, dc.o, dc.qb)
		for i := range dc.x {
			dc.x[i] += dc.o[i]
		}

		rmsNorm(dc.x, l.n2, dc.h)
		l.crossQ.apply(dc.h, 1, dc.q, dc.qb)
		for i := range dc.q {
			dc.q[i] *= qscale
		}
		for hh := 0; hh < c.Heads; hh++ {
			attend(dc.q[hh*hd:(hh+1)*hd], dc.ks[li], dc.vs[li], dc.srcLen, d, hh*hd, dc.att[hh*hd:(hh+1)*hd], dc.scores)
		}
		l.crossO.apply(dc.att, 1, dc.o, dc.qb)
		for i := range dc.x {
			dc.x[i] += dc.o[i]
		}

		rmsNorm(dc.x, l.n3, dc.h)
		l.w13.apply(dc.h, 1, dc.g, dc.qb)
		m.swiglu(dc.g, dc.ff, 1)
		l.w2.apply(dc.ff, 1, dc.o, dc.qb)
		for i := range dc.x {
			dc.x[i] += dc.o[i]
		}
	}
	rmsNorm(dc.x, m.decNorm, dc.h)
	m.lmHead.apply(dc.h, 1, dc.logits, dc.qb)
	best := 0
	for i, v := range dc.logits {
		if v > dc.logits[best] {
			best = i
		}
	}
	return best
}

// generate translates one tokenized sentence greedily.
func (m *model) generate(ids []int) []int {
	if len(ids) > m.cfg.MaxSrcLen {
		ids = ids[:m.cfg.MaxSrcLen]
	}
	ids = append(append([]int(nil), ids...), m.cfg.EOS)
	ks, vs := m.encode(ids)
	maxSteps := min(2*len(ids)+10, m.cfg.MaxPos)
	dc := m.newDecoder(ks, vs, len(ids), maxSteps)
	var out []int
	t := m.cfg.BOS
	for i := 0; i < maxSteps; i++ {
		t = dc.step(t)
		if t == m.cfg.EOS {
			break
		}
		out = append(out, t)
	}
	return out
}
