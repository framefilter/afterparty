package wakeword

// concat: Verkettung entlang einer Achse; alle Eingaben müssen wie die Ausgabe quantisiert sein.
func (g *graph) concat(op *operator) error {
	out := g.t[op.out[0]]
	axis := int(op.opts.i32(0, 0))
	if axis < 0 {
		axis += len(out.shape)
	}
	if axis < 0 || axis >= len(out.shape) {
		return errModel
	}
	outer := 1
	for _, d := range out.shape[:axis] {
		outer *= d
	}
	pos := 0
	for o := range outer {
		for _, i := range op.in {
			in := g.t[i]
			if len(in.scale) > 0 && (in.scale[0] != out.scale[0] || in.zp[0] != out.zp[0]) {
				return errModel
			}
			blk := in.size() / outer
			if pos+blk > len(out.i8) {
				return errModel
			}
			copy(out.i8[pos:pos+blk], in.i8[o*blk:(o+1)*blk])
			pos += blk
		}
	}
	if pos != len(out.i8) {
		return errModel
	}
	return nil
}

// sliceAxis: Anfang, Ende und Schritt einer Achse (negative Angaben zählen vom Ende, Masken: ganze Achse).
func sliceAxis(d, b, e, s int, wholeBegin, wholeEnd bool) (lo, hi, st int, ok bool) {
	if s <= 0 {
		return 0, 0, 0, false
	}
	if wholeBegin {
		b = 0
	}
	if wholeEnd {
		e = d
	}
	if b < 0 {
		b += d
	}
	if e < 0 {
		e += d
	}
	return min(max(b, 0), d), min(max(e, 0), d), s, true
}

// stridedSlice: Ausschnitt mit Schrittweite; Masken für Anfang und Ende, keine Achsen-Tricks.
func (g *graph) stridedSlice(op *operator) error {
	in, out := g.t[op.in[0]], g.t[op.out[0]]
	begin, end, stride := g.t[op.in[1]].i32, g.t[op.in[2]].i32, g.t[op.in[3]].i32
	r := len(in.shape)
	bm, em := op.opts.i32(0, 0), op.opts.i32(1, 0)
	if op.opts.i32(2, 0) != 0 || op.opts.i32(3, 0) != 0 || op.opts.i32(4, 0) != 0 || len(begin) != r || len(end) != r ||
		len(stride) != r {
		return errModel
	}
	lo, hi, st := make([]int, r), make([]int, r), make([]int, r)
	for a := range r {
		var ok bool
		lo[a], hi[a], st[a], ok = sliceAxis(in.shape[a], int(begin[a]), int(end[a]), int(stride[a]), bm&(1<<a) != 0, em&(1<<a) != 0)
		if !ok || max(0, (hi[a]-lo[a]+st[a]-1)/st[a]) != out.shape[a] {
			return errModel
		}
	}
	copySlice(in, out, lo, hi, st)
	return nil
}

// copySlice kopiert den Ausschnitt; hinten ganz genommene Achsen sind ein zusammenhängender Block und gehen am Stück.
func copySlice(in, out *tensor, lo, hi, st []int) {
	r := len(lo)
	blk, inner := 1, r
	for inner > 0 && lo[inner-1] == 0 && hi[inner-1] == in.shape[inner-1] && st[inner-1] == 1 {
		inner--
		blk *= in.shape[inner]
	}
	idx := make([]int, inner)
	copy(idx, lo[:inner])
	for k := 0; k < len(out.i8); k += blk {
		off := 0
		for a := range inner {
			off = off*in.shape[a] + idx[a]
		}
		copy(out.i8[k:k+blk], in.i8[off*blk:])
		for a := inner - 1; a >= 0; a-- {
			if idx[a] += st[a]; idx[a] < hi[a] {
				break
			}
			idx[a] = lo[a]
		}
	}
}

// splits prüft SPLIT_V: Achse, Größen (höchstens eine -1 für den Rest), Ausgaben mit passender Form und derselben
// Quantisierung wie die Eingabe. Liefert die Achse und die Größen.
func (g *graph) splits(op *operator) (int, []int, error) {
	in, sz, ax := g.t[op.in[0]], g.t[op.in[1]].i32, g.t[op.in[2]].i32
	if len(ax) != 1 || len(sz) != len(op.out) || len(in.scale) == 0 {
		return 0, nil, errModel
	}
	axis := int(ax[0])
	if axis < 0 {
		axis += len(in.shape)
	}
	if axis < 0 || axis >= len(in.shape) {
		return 0, nil, errModel
	}
	sizes, ok := splitSizes(sz, in.shape[axis])
	if !ok {
		return 0, nil, errModel
	}
	for k, i := range op.out {
		if !g.splitOutOK(in, i, axis, sizes[k]) {
			return 0, nil, errModel
		}
	}
	return axis, sizes, nil
}

// splitSizes: Größen der Stücke; eine -1 nimmt den Rest, zusammen ergeben sie genau die Länge der Achse.
func splitSizes(sz []int32, n int) ([]int, bool) {
	sizes, rest, sum := make([]int, len(sz)), -1, 0
	for k, v := range sz {
		switch {
		case v == -1 && rest < 0:
			rest = k
		case v < 0:
			return nil, false
		default:
			sizes[k] = int(v)
			sum += int(v)
		}
	}
	if rest >= 0 {
		sizes[rest] = n - sum
		sum = n
	}
	return sizes, sum == n && (rest < 0 || sizes[rest] >= 0)
}

func (g *graph) splitOutOK(in *tensor, i, axis, size int) bool {
	if !g.typeIs(i, typeInt8) {
		return false
	}
	out := g.t[i]
	return len(out.shape) == len(in.shape) && out.shape[axis] == size &&
		out.size() == in.size()/max(in.shape[axis], 1)*size && len(out.scale) > 0 && out.scale[0] == in.scale[0] &&
		out.zp[0] == in.zp[0]
}

// splitV: Stücke entlang der Achse nacheinander in die Ausgaben kopieren.
func (g *graph) splitV(op *operator) error {
	axis, sizes, err := g.splits(op)
	if err != nil {
		return err
	}
	in := g.t[op.in[0]]
	inner := 1
	for _, d := range in.shape[axis+1:] {
		inner *= d
	}
	outer, row := in.size()/max(in.shape[axis]*inner, 1), in.shape[axis]*inner
	off := 0
	for k, i := range op.out {
		blk := sizes[k] * inner
		for o := range outer {
			copy(g.t[i].i8[o*blk:(o+1)*blk], in.i8[o*row+off:])
		}
		off += blk
	}
	return nil
}
