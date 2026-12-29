package wakeword

import (
	"encoding/binary"
	"fmt"
)

// Eingebauter Interpreter für die gestreamten, int8-quantisierten microWakeWord-Modelle. Er kennt genau die
// Operationen, die diese Modelle brauchen, und rechnet sie wie die Referenz-Kernels von TensorFlow Lite.

const (
	opConcat       = 2
	opConv2D       = 3
	opDepthwise    = 4
	opFullyConn    = 9
	opLogistic     = 14
	opReshape      = 22
	opStridedSlice = 45
	opSplitV       = 102
	opQuantize     = 114
	opCallOnce     = 129
	opVarHandle    = 142
	opReadVar      = 143
	opAssignVar    = 144

	typeInt32    = 2
	typeUint8    = 3
	typeInt8     = 9
	typeResource = 13
)

type tensor struct {
	shape  []int
	typ    int
	i8     []int8 // int8 und uint8 (verschoben um 128 nicht: uint8 steht in u8)
	u8     []uint8
	i32    []int32
	scale  []float32
	zp     []int64
	varKey string // Ressource: Name der Variable
}

const maxElems = 1 << 20 // Obergrenze je Tensor (die Modelle brauchen wenige Tausend)

func (t *tensor) size() int {
	n := 1
	for _, d := range t.shape {
		n *= d
	}
	return n
}

func validShape(shape []int) bool {
	n := 1
	for _, d := range shape {
		if d <= 0 || d > maxElems {
			return false
		}
		if n > maxElems/d { // not n*d: that wraps around on 32 bits
			return false
		}
		n *= d
	}
	return true
}

type operator struct {
	code    int
	in, out []int
	opts    table
	// vorberechnet in prepare
	mult   []int32
	shift  []int
	actMin int32
	actMax int32
}

type graph struct {
	t   []*tensor
	ops []*operator
	in  []int
	out []int
}

// Model: geladenes Modell mit seinem Zustand (Variablen der Streaming-Schichten).
type Model struct {
	g        []*graph
	vars     map[string][]int8
	initDone bool
}

func parseTensor(t table, buffers []table) (*tensor, error) {
	ts := &tensor{shape: t.ints(0), typ: int(t.u8(1, 0))}
	if !validShape(ts.shape) {
		return nil, errModel
	}
	if q := t.table(4); q.f != nil {
		ts.scale, ts.zp = q.floats(2), q.longs(3)
	}
	bi := int(uint32(t.i32(2, 0)))
	var data []byte
	if bi > 0 && bi < len(buffers) {
		data = buffers[bi].bytes(0)
	}
	n := ts.size()
	switch ts.typ {
	case typeInt8:
		ts.i8 = make([]int8, n)
		if data != nil {
			if len(data) != n {
				return nil, errModel
			}
			for i, b := range data {
				ts.i8[i] = int8(b)
			}
		}
	case typeUint8:
		ts.u8 = make([]uint8, n)
		copy(ts.u8, data)
	case typeInt32:
		ts.i32 = make([]int32, n)
		if data != nil {
			if len(data) != 4*n {
				return nil, errModel
			}
			for i := range ts.i32 {
				ts.i32[i] = int32(binary.LittleEndian.Uint32(data[4*i:]))
			}
		}
	case typeResource:
	default:
		return nil, fmt.Errorf("Tensortyp %d nicht unterstützt", ts.typ)
	}
	return ts, nil
}

// Load liest ein .tflite-Modell. Eine kaputte Datei ergibt einen Fehler; als letzte Sicherung wird auch ein
// Laufzeitfehler beim Prüfen zum Fehler.
func Load(b []byte) (m *Model, err error) {
	defer func() {
		if r := recover(); r != nil {
			m, err = nil, errModel
		}
	}()
	if err := over("file size", len(b), limits.FileBytes); err != nil {
		return nil, err
	}
	f := &fb{b: b}
	root := f.root()
	var codes []int
	for _, oc := range root.tables(1) {
		codes = append(codes, max(int(oc.i32(3, 0)), int(int8(oc.u8(0, 0)))))
	}
	subgraphs := root.tables(2)
	if err := countModel(subgraphs, codes); err != nil {
		return nil, err
	}
	buffers := root.tables(4)
	m = &Model{vars: map[string][]int8{}}
	for _, sg := range subgraphs {
		g, err := parseGraph(sg, buffers, codes)
		if err != nil {
			return nil, err
		}
		m.g = append(m.g, g)
	}
	if f.err != nil {
		return nil, f.err
	}
	if len(m.g) == 0 || len(m.g[0].in) != 1 || len(m.g[0].out) != 1 || m.g[0].t[m.g[0].in[0]].typ != typeInt8 ||
		m.g[0].t[m.g[0].out[0]].size() != 1 {
		return nil, errModel
	}
	if !usableInput(m) {
		return nil, errModel
	}
	if err := m.prepareAll(); err != nil {
		return nil, err
	}
	return m, f.err
}

// usableInput: the detector calculates with the input's scale and size outside of Invoke, where nothing catches a panic.
func usableInput(m *Model) bool {
	in := m.g[0].t[m.g[0].in[0]]
	return len(in.scale) > 0 && len(in.zp) > 0 && in.scale[0] > 0 && in.size() == m.Stride()*Channels
}

// prepareAll: alle Operationen prüfen und vorrechnen, dann die Kosten je Schritt gegen die Grenze.
func (m *Model) prepareAll() error {
	for _, g := range m.g {
		for _, op := range g.ops {
			if err := g.prepare(op); err != nil {
				return err
			}
		}
	}
	return over("cost", m.cost(), limits.Cost)
}

func parseGraph(sg table, buffers []table, codes []int) (*graph, error) {
	g := &graph{in: sg.ints(1), out: sg.ints(2)}
	defer func() {
		for _, i := range append(append([]int(nil), g.in...), g.out...) {
			if i < 0 || i >= len(g.t) {
				g.in, g.out = nil, nil
			}
		}
	}()
	for _, tt := range sg.tables(0) {
		ts, err := parseTensor(tt, buffers)
		if err != nil {
			return nil, err
		}
		g.t = append(g.t, ts)
	}
	for _, ot := range sg.tables(3) {
		ci := int(uint32(ot.i32(0, 0)))
		if ci >= len(codes) {
			return nil, errModel
		}
		op := &operator{code: codes[ci], in: ot.ints(1), out: ot.ints(2), opts: ot.table(4)}
		for _, i := range append(append([]int(nil), op.in...), op.out...) {
			if i < -1 || i >= len(g.t) {
				return nil, errModel
			}
		}
		g.ops = append(g.ops, op)
	}
	return g, nil
}
