// Nach den Referenz-Kernels von TensorFlow Lite (Apache-2.0, The TensorFlow Authors), siehe NOTICE.

package wakeword

import (
	"fmt"
	"math"
)

func (g *graph) tensorAt(i int) *tensor {
	if i < 0 {
		return nil
	}
	return g.t[i]
}

// prepare prüft eine Operation und rechnet ihre Festkomma-Faktoren vor.
func (g *graph) prepare(op *operator) error {
	need := map[int]int{opConv2D: 2, opDepthwise: 2, opFullyConn: 2, opLogistic: 1, opQuantize: 1, opReshape: 1,
		opStridedSlice: 4, opSplitV: 3, opReadVar: 1, opAssignVar: 2, opConcat: 1, opVarHandle: 0, opCallOnce: 0}
	n, ok := need[op.code]
	if !ok {
		return fmt.Errorf("Operation %d nicht unterstützt", op.code)
	}
	if len(op.in) < n || !g.typesOK(op) {
		return errModel
	}
	switch op.code {
	case opConv2D:
		return g.prepareConv(op, int(op.opts.u8(3, 0)))
	case opDepthwise:
		return g.prepareConv(op, int(op.opts.u8(4, 0)))
	case opFullyConn:
		in, w, out := g.t[op.in[0]], g.t[op.in[1]], g.t[op.out[0]]
		if !quantized(in, w, out) {
			return errModel
		}
		m, s := quantizeMultiplier(float64(in.scale[0]*w.scale[0]) / float64(out.scale[0]))
		op.mult, op.shift = []int32{m}, []int{s}
		op.actMin, op.actMax = actRange(int(op.opts.u8(0, 0)), out.scale[0], out.zp[0])
	case opQuantize:
		in, out := g.t[op.in[0]], g.t[op.out[0]]
		if !quantized(in, out) {
			return errModel
		}
		m, s := quantizeMultiplier(float64(in.scale[0]) / float64(out.scale[0]))
		op.mult, op.shift = []int32{m}, []int{s}
	case opVarHandle:
		g.t[op.out[0]].varKey = op.opts.str(0) + "/" + op.opts.str(1)
	}
	return g.checkShapes(op)
}

// Typen je Operation: Eingaben und Ausgaben in Reihenfolge; typeAny8 = int8 oder uint8, typeOptI32 = int32 oder
// nicht belegt (-1). Concatenation: alle Eingaben wie die erste.
const (
	typeAny8   = -2
	typeOptI32 = -3
)

var opTypes = map[int][2][]int{
	opVarHandle:    {nil, {typeResource}},
	opCallOnce:     {nil, nil},
	opReadVar:      {{typeResource}, {typeInt8}},
	opAssignVar:    {{typeResource, typeInt8}, nil},
	opStridedSlice: {{typeInt8, typeInt32, typeInt32, typeInt32}, {typeInt8}},
	opQuantize:     {{typeInt8}, {typeAny8}},
	opConv2D:       {{typeInt8, typeInt8, typeOptI32}, {typeInt8}},
	opDepthwise:    {{typeInt8, typeInt8, typeOptI32}, {typeInt8}},
	opFullyConn:    {{typeInt8, typeInt8, typeOptI32}, {typeInt8}},
	opConcat:       {{typeInt8}, {typeInt8}},
	opSplitV:       {{typeInt8, typeInt32, typeInt32}, {typeInt8}},
	opReshape:      {{typeInt8}, {typeInt8}},
	opLogistic:     {{typeInt8}, {typeInt8}},
}

func (g *graph) typeIs(i, want int) bool {
	if i == -1 {
		return want == typeOptI32
	}
	if i < 0 || i >= len(g.t) {
		return false
	}
	t := g.t[i].typ
	return t == want || want == typeAny8 && (t == typeInt8 || t == typeUint8) || want == typeOptI32 && t == typeInt32
}

// typesOK: Ein- und Ausgaben haben die Typen, die die Kernels voraussetzen.
func (g *graph) typesOK(op *operator) bool {
	spec := opTypes[op.code]
	ins := op.in
	if op.code == opConcat {
		ins = ins[:min(len(ins), 1)]
		for _, i := range op.in {
			if !g.typeIs(i, typeInt8) {
				return false
			}
		}
	}
	return g.matches(ins, spec[0]) && len(op.out) >= len(spec[1]) && g.matches(op.out[:len(spec[1])], spec[1])
}

func (g *graph) matches(idx, want []int) bool {
	for k, w := range want {
		i := -1
		if k < len(idx) {
			i = idx[k]
		}
		if !g.typeIs(i, w) {
			return false
		}
	}
	return true
}

func quantized(ts ...*tensor) bool {
	for _, t := range ts {
		if t == nil || len(t.scale) == 0 || len(t.zp) == 0 {
			return false
		}
	}
	return true
}

func (g *graph) prepareConv(op *operator, act int) error {
	in, w, out := g.t[op.in[0]], g.t[op.in[1]], g.t[op.out[0]]
	if !quantized(in, w, out) || len(in.shape) != 4 || len(w.shape) != 4 || len(out.shape) != 4 {
		return errModel
	}
	oc := out.shape[3]
	if !convShapesOK(op.code, in.shape, w.shape, out.shape) || len(w.scale) != 1 && len(w.scale) < oc {
		return errModel
	}
	op.mult, op.shift = make([]int32, oc), make([]int, oc)
	for c := range oc {
		fs := w.scale[min(c, len(w.scale)-1)]
		op.mult[c], op.shift[c] = quantizeMultiplier(float64(in.scale[0]) * float64(fs) / float64(out.scale[0]))
	}
	op.actMin, op.actMax = actRange(act, out.scale[0], out.zp[0])
	if b := g.tensorAt(opIn(op, 2)); b != nil && len(b.i32) != oc {
		return errModel
	}
	return nil
}

// convShapesOK: Filter passt zu Ein- und Ausgabe (eine Charge).
func convShapesOK(code int, in, w, out []int) bool {
	if out[0] != 1 {
		return false
	}
	if code == opConv2D {
		return w[0] == out[3] && w[3] == in[3]
	}
	return w[0] == 1 && w[3] == out[3] && out[3]%in[3] == 0
}

func opIn(op *operator, i int) int {
	if i < len(op.in) {
		return op.in[i]
	}
	return -1
}

// checkShapes: Größen, die die Kernels ohne weitere Prüfung voraussetzen.
func (g *graph) checkShapes(op *operator) error {
	switch op.code {
	case opReshape, opLogistic, opQuantize:
		if g.t[op.in[0]].size() != g.t[op.out[0]].size() {
			return errModel
		}
	case opFullyConn:
		in, w, out := g.t[op.in[0]], g.t[op.in[1]], g.t[op.out[0]]
		if len(w.shape) != 2 || in.size()%w.shape[1] != 0 || out.size() != in.size()/w.shape[1]*w.shape[0] {
			return errModel
		}
	case opSplitV:
		if _, _, err := g.splits(op); err != nil {
			return err
		}
	}
	return nil
}

func (m *Model) run(g *graph) error {
	for _, op := range g.ops {
		if err := m.exec(g, op); err != nil {
			return err
		}
	}
	return nil
}

// kernels: Operationen ohne Zustand des Modells.
var kernels = map[int]func(g *graph, op *operator) error{
	opReshape: func(g *graph, op *operator) error { copy(g.t[op.out[0]].i8, g.t[op.in[0]].i8); return nil },
	opConcat:  (*graph).concat, opStridedSlice: (*graph).stridedSlice, opSplitV: (*graph).splitV,
	opConv2D:    func(g *graph, op *operator) error { g.conv(op); return nil },
	opDepthwise: func(g *graph, op *operator) error { g.depthwise(op); return nil },
	opFullyConn: func(g *graph, op *operator) error { g.fullyConnected(op); return nil },
	opLogistic:  func(g *graph, op *operator) error { g.logistic(op); return nil },
	opQuantize:  func(g *graph, op *operator) error { g.quantize(op); return nil },
	opVarHandle: func(*graph, *operator) error { return nil },
}

func (m *Model) exec(g *graph, op *operator) error {
	switch op.code {
	case opCallOnce:
		if m.initDone {
			return nil
		}
		m.initDone = true
		i := int(op.opts.i32(0, 0))
		if i <= 0 || i >= len(m.g) {
			return errModel
		}
		return m.run(m.g[i])
	case opReadVar:
		v, out := m.vars[g.t[op.in[0]].varKey], g.t[op.out[0]]
		if len(v) != len(out.i8) {
			return fmt.Errorf("Variable %q fehlt", g.t[op.in[0]].varKey)
		}
		copy(out.i8, v)
		return nil
	case opAssignVar:
		m.vars[g.t[op.in[0]].varKey] = append([]int8(nil), g.t[op.in[1]].i8...)
		return nil
	}
	return kernels[op.code](g, op)
}

type convGeom struct {
	ih, iw, ic, fh, fw, oh, ow, oc int
	sh, sw, dh, dw, ph, pw         int
}

func (g *graph) geom(op *operator, slots [5]int) convGeom {
	in, w, out := g.t[op.in[0]], g.t[op.in[1]], g.t[op.out[0]]
	o := op.opts
	c := convGeom{ih: in.shape[1], iw: in.shape[2], ic: in.shape[3], fh: w.shape[1], fw: w.shape[2], oh: out.shape[1],
		ow: out.shape[2], oc: out.shape[3], sw: int(o.i32(slots[0], 1)), sh: int(o.i32(slots[1], 1)),
		dw: int(o.i32(slots[2], 1)), dh: int(o.i32(slots[3], 1))}
	pad := func(in, f, out, s, d int) int { return max(0, ((out-1)*s+(f-1)*d+1-in)/2) }
	if o.u8(slots[4], 0) == 0 { // SAME
		c.ph, c.pw = pad(c.ih, c.fh, c.oh, c.sh, c.dh), pad(c.iw, c.fw, c.ow, c.sw, c.dw)
	}
	return c
}

func (g *graph) finish(op *operator, acc int32, c int) int8 {
	out := g.t[op.out[0]]
	acc = multiplyByQuantizedMultiplier(acc, op.mult[c], op.shift[c]) + int32(out.zp[0])
	return int8(clamp32(acc, op.actMin, op.actMax))
}

// tap: ein Punkt unter dem Filter, der im Bild liegt (Filterzeile, -spalte, Bildzeile, -spalte).
type tap struct{ fy, fx, y, x int }

// taps: die Filterpositionen über dem Ausgabepunkt (oy, ox), die im Bild liegen (Rand: Polsterung zählt nicht).
func (c convGeom) taps(oy, ox int, buf []tap) []tap {
	buf = buf[:0]
	for fy := range c.fh {
		y := oy*c.sh - c.ph + fy*c.dh
		if y < 0 || y >= c.ih {
			continue
		}
		for fx := range c.fw {
			if x := ox*c.sw - c.pw + fx*c.dw; x >= 0 && x < c.iw {
				buf = append(buf, tap{fy, fx, y, x})
			}
		}
	}
	return buf
}

func biasAt(b *tensor, i int) int32 {
	if b == nil {
		return 0
	}
	return b.i32[i]
}

// dot: Summe f[i]*(x[i]+off), wie die Referenz in int32.
func dot(f, x []int8, off int32) int32 {
	var acc int32
	for i := range f {
		acc += int32(f[i]) * (int32(x[i]) + off)
	}
	return acc
}

// conv: Faltung NHWC, Filter OHWI, je Ausgabekanal quantisiert (eine Charge).
func (g *graph) conv(op *operator) {
	in, w, out, bias := g.t[op.in[0]], g.t[op.in[1]], g.t[op.out[0]], g.tensorAt(opIn(op, 2))
	c := g.geom(op, [5]int{1, 2, 4, 5, 0})
	inOff := -int32(in.zp[0])
	var buf []tap
	for oy := range c.oh {
		for ox := range c.ow {
			buf = c.taps(oy, ox, buf)
			for oc := range c.oc {
				acc := biasAt(bias, oc)
				for _, t := range buf {
					f := w.i8[((oc*c.fh+t.fy)*c.fw+t.fx)*c.ic:][:c.ic]
					acc += dot(f, in.i8[(t.y*c.iw+t.x)*c.ic:][:c.ic], inOff)
				}
				out.i8[(oy*c.ow+ox)*c.oc+oc] = g.finish(op, acc, oc)
			}
		}
	}
}

// depthwise: Faltung je Kanal, Filter 1HWC. Je Ausgabepunkt laufen alle Kanäle gemeinsam über die Filterpunkte
// (zusammenhängende Speicherzugriffe, keine Division in der innersten Schleife).
func (g *graph) depthwise(op *operator) {
	in, w, out, bias := g.t[op.in[0]], g.t[op.in[1]], g.t[op.out[0]], g.tensorAt(opIn(op, 2))
	c := g.geom(op, [5]int{1, 2, 5, 6, 0})
	dm := c.oc / c.ic
	inOff := -int32(in.zp[0])
	acc := make([]int32, c.oc)
	var buf []tap
	for oy := range c.oh {
		for ox := range c.ow {
			for oc := range acc {
				acc[oc] = biasAt(bias, oc)
			}
			for _, t := range c.taps(oy, ox, buf) {
				f, x := w.i8[(t.fy*c.fw+t.fx)*c.oc:][:c.oc], in.i8[(t.y*c.iw+t.x)*c.ic:][:c.ic]
				depthTap(acc, f, x, dm, inOff)
			}
			for oc, a := range acc {
				out.i8[(oy*c.ow+ox)*c.oc+oc] = g.finish(op, a, oc)
			}
		}
	}
}

func depthTap(acc []int32, f, x []int8, dm int, off int32) {
	if dm == 1 {
		x = x[:len(acc)]
		for oc := range acc {
			acc[oc] += int32(f[oc]) * (int32(x[oc]) + off)
		}
		return
	}
	for oc := range acc {
		acc[oc] += int32(f[oc]) * (int32(x[oc/dm]) + off)
	}
}

func (g *graph) fullyConnected(op *operator) {
	in, w, out, bias := g.t[op.in[0]], g.t[op.in[1]], g.t[op.out[0]], g.tensorAt(opIn(op, 2))
	units, depth := w.shape[0], w.shape[1]
	inOff, wOff := -int32(in.zp[0]), -int32(w.zp[0])
	for b := range in.size() / depth {
		for u := range units {
			acc := biasAt(bias, u)
			for d := range depth {
				acc += (int32(w.i8[u*depth+d]) + wOff) * (int32(in.i8[b*depth+d]) + inOff)
			}
			out.i8[b*units+u] = g.finish(op, acc, 0)
		}
	}
}

// logistic: Sigmoid über den entquantisierten Wert (weicht von der Festkomma-Referenz höchstens um 1/256 ab).
func (g *graph) logistic(op *operator) {
	in, out := g.t[op.in[0]], g.t[op.out[0]]
	for i, v := range in.i8 {
		x := float64(int32(v)-int32(in.zp[0])) * float64(in.scale[0])
		q := math.Round(1/(1+math.Exp(-x))/float64(out.scale[0])) + float64(out.zp[0])
		out.i8[i] = int8(min(max(q, -128), 127))
	}
}

// quantize: int8 nach uint8 (oder int8) umrechnen.
func (g *graph) quantize(op *operator) {
	in, out := g.t[op.in[0]], g.t[op.out[0]]
	for i, v := range in.i8 {
		q := multiplyByQuantizedMultiplier(int32(v)-int32(in.zp[0]), op.mult[0], op.shift[0]) + int32(out.zp[0])
		if out.typ == typeUint8 {
			out.u8[i] = uint8(clamp32(q, 0, 255))
		} else {
			out.i8[i] = int8(clamp32(q, -128, 127))
		}
	}
}
