package translate

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strings"
	"unsafe"
)

// A minimal reader for the two ONNX files of ZeroPoint-MT. It reads only
// what inference needs: the initializers (weights) and, from the
// MatMulInteger nodes, which weight belongs to which projection. The model
// file stays memory-mapped; int8 weights are views into it, not copies.

const (
	onnxFloat = 1
	onnxInt8  = 3
)

type tensor struct {
	dims []int64
	typ  int64
	raw  []byte
	i32  []byte
}

func (t tensor) size() int {
	n := 1
	for _, d := range t.dims {
		n *= int(d)
	}
	return n
}

type onnxGraph struct {
	inits map[string]tensor
	// role ("enc.0/attn/qkv", "lm_head", ...) -> name of its int8 weight
	matmuls map[string]string
}

var errProto = errors.New("translate: malformed onnx file")

func varint(b []byte) (uint64, int) {
	var v uint64
	for i := 0; i < len(b) && i < 10; i++ {
		v |= uint64(b[i]&0x7f) << (7 * i)
		if b[i] < 0x80 {
			return v, i + 1
		}
	}
	return 0, 0
}

// fields calls fn for every field of one protobuf message. For
// length-delimited fields val is the payload; for varints num holds the value.
func fields(b []byte, fn func(field int, wire int, num uint64, val []byte) error) error {
	for len(b) > 0 {
		key, n := varint(b)
		if n == 0 {
			return errProto
		}
		b = b[n:]
		field, wire := int(key>>3), int(key&7)
		switch wire {
		case 0:
			v, n := varint(b)
			if n == 0 {
				return errProto
			}
			b = b[n:]
			if err := fn(field, wire, v, nil); err != nil {
				return err
			}
		case 1:
			if len(b) < 8 {
				return errProto
			}
			b = b[8:]
		case 5:
			if len(b) < 4 {
				return errProto
			}
			b = b[4:]
		case 2:
			l, n := varint(b)
			if n == 0 || uint64(len(b)-n) < l {
				return errProto
			}
			if err := fn(field, wire, 0, b[n:n+int(l)]); err != nil {
				return err
			}
			b = b[n+int(l):]
		default:
			return errProto
		}
	}
	return nil
}

func parseONNX(data []byte) (*onnxGraph, error) {
	g := &onnxGraph{inits: map[string]tensor{}, matmuls: map[string]string{}}
	err := fields(data, func(f, w int, _ uint64, v []byte) error {
		if f != 7 || w != 2 { // ModelProto.graph
			return nil
		}
		return fields(v, func(f, w int, _ uint64, v []byte) error {
			switch {
			case f == 5 && w == 2: // GraphProto.initializer
				return g.addInit(v)
			case f == 1 && w == 2: // GraphProto.node
				return g.addNode(v)
			}
			return nil
		})
	})
	if err != nil {
		return nil, err
	}
	return g, nil
}

func (g *onnxGraph) addInit(b []byte) error {
	var t tensor
	var name string
	err := fields(b, func(f, w int, num uint64, v []byte) error {
		switch f {
		case 1: // dims, packed or not
			if w == 0 {
				t.dims = append(t.dims, int64(num))
				return nil
			}
			for len(v) > 0 {
				d, n := varint(v)
				if n == 0 {
					return errProto
				}
				t.dims = append(t.dims, int64(d))
				v = v[n:]
			}
		case 2:
			t.typ = int64(num)
		case 8:
			name = string(v)
		case 9:
			t.raw = v
		case 4: // float_data, packed
			if w == 2 {
				t.raw = v
			}
		case 5: // int32_data, packed varints (int8 tensors may use it)
			if w == 2 {
				for len(v) > 0 {
					x, n := varint(v)
					if n == 0 {
						return errProto
					}
					t.i32 = append(t.i32, byte(int8(int32(x))))
					v = v[n:]
				}
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if t.raw == nil && t.i32 != nil {
		t.raw = t.i32
	}
	g.inits[name] = t
	return nil
}

func (g *onnxGraph) addNode(b []byte) error {
	var in, out []string
	var op string
	err := fields(b, func(f, w int, _ uint64, v []byte) error {
		switch f {
		case 1:
			in = append(in, string(v))
		case 2:
			out = append(out, string(v))
		case 4:
			op = string(v)
		}
		return nil
	})
	if err != nil || op != "MatMulInteger" || len(in) < 2 || len(out) < 1 {
		return err
	}
	// "/enc.0/attn/qkv/MatMul_output_0_output_quantized" -> "enc.0/attn/qkv"
	role, _, ok := strings.Cut(strings.TrimPrefix(out[0], "/"), "/MatMul")
	if !ok {
		return fmt.Errorf("translate: unexpected node output %q", out[0])
	}
	g.matmuls[role] = in[1]
	return nil
}

func (g *onnxGraph) floats(name string, n int) ([]float32, error) {
	t, ok := g.inits[name]
	if !ok {
		return nil, fmt.Errorf("translate: missing weight %s", name)
	}
	if t.typ != onnxFloat || len(t.raw) != 4*n || t.size() != n {
		return nil, fmt.Errorf("translate: weight %s has an unexpected shape", name)
	}
	out := make([]float32, n)
	for i := range out {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(t.raw[4*i:]))
	}
	return out, nil
}

func (g *onnxGraph) int8s(name string, n int) ([]int8, error) {
	t, ok := g.inits[name]
	if !ok {
		return nil, fmt.Errorf("translate: missing weight %s", name)
	}
	if t.typ != onnxInt8 || len(t.raw) != n || t.size() != n {
		return nil, fmt.Errorf("translate: weight %s has an unexpected shape", name)
	}
	if n == 0 {
		return nil, nil
	}
	return unsafe.Slice((*int8)(unsafe.Pointer(&t.raw[0])), n), nil
}

// linear is an int8 weight of shape [in, out] with one scale per output
// column, as the int8 export stores it (all zero points are 0).
type linear struct {
	in, out int
	w       []int8
	scale   []float32
	colSum  []int32
}

func (g *onnxGraph) linear(role string, in, out int) (*linear, error) {
	name, ok := g.matmuls[role]
	if !ok {
		return nil, fmt.Errorf("translate: missing projection %s", role)
	}
	w, err := g.int8s(name, in*out)
	if err != nil {
		return nil, err
	}
	base := strings.TrimSuffix(name, "_quantized")
	scale, err := g.floats(base+"_scale", out)
	if err != nil {
		return nil, err
	}
	zp, err := g.int8s(base+"_zero_point", out)
	if err != nil {
		return nil, err
	}
	for _, z := range zp {
		if z != 0 {
			return nil, fmt.Errorf("translate: %s has a non-zero weight zero point", role)
		}
	}
	l := &linear{in: in, out: out, w: w, scale: scale, colSum: make([]int32, out)}
	for k := 0; k < in; k++ {
		row := w[k*out : (k+1)*out]
		for j, v := range row {
			l.colSum[j] += int32(v)
		}
	}
	return l, nil
}

// embedding is an int8 table with one scale per row.
type embedding struct {
	dim   int
	q     []int8
	scale []float32
}

func (g *onnxGraph) embedding(prefix string, rows, dim int) (*embedding, error) {
	q, err := g.int8s(prefix+".weight_q8", rows*dim)
	if err != nil {
		return nil, err
	}
	s, err := g.floats(prefix+".weight_s", rows)
	if err != nil {
		return nil, err
	}
	return &embedding{dim: dim, q: q, scale: s}, nil
}

func (e *embedding) row(id int, dst []float32) {
	s := e.scale[id]
	for i, v := range e.q[id*e.dim : (id+1)*e.dim] {
		dst[i] = float32(v) * s
	}
}
