package wakeword

import (
	"slices"
	"testing"
)

// SPLIT_V (im Modell "Okay Nabu"): teilt entlang einer Achse in Stücke der angegebenen Größen; -1 nimmt den Rest.
func TestSplitV(t *testing.T) {
	q := func(shape []int, v []int8) *tensor {
		return &tensor{shape: shape, typ: typeInt8, i8: v, scale: []float32{0.5}, zp: []int64{-3}}
	}
	for _, sizes := range [][]int32{{1, 3}, {1, -1}} {
		g := &graph{t: []*tensor{
			q([]int{1, 2, 1, 4}, []int8{1, 2, 3, 4, 5, 6, 7, 8}),
			{shape: []int{2}, typ: typeInt32, i32: sizes},
			{shape: []int{}, typ: typeInt32, i32: []int32{-1}},
			q([]int{1, 2, 1, 1}, make([]int8, 2)),
			q([]int{1, 2, 1, 3}, make([]int8, 6)),
		}}
		op := &operator{code: opSplitV, in: []int{0, 1, 2}, out: []int{3, 4}}
		if err := g.prepare(op); err != nil {
			t.Fatalf("%v: prepare: %v", sizes, err)
		}
		if err := kernels[opSplitV](g, op); err != nil {
			t.Fatalf("%v: %v", sizes, err)
		}
		if a, b := g.t[3].i8, g.t[4].i8; !slices.Equal(a, []int8{1, 5}) || !slices.Equal(b, []int8{2, 3, 4, 6, 7, 8}) {
			t.Fatalf("%v: %v %v", sizes, a, b)
		}
	}
	// Größen passen nicht zur Achse, oder die Ausgabe hat eine andere Quantisierung: abgewiesen
	bad := &graph{t: []*tensor{
		q([]int{1, 4}, make([]int8, 4)), {shape: []int{2}, typ: typeInt32, i32: []int32{1, 2}},
		{shape: []int{}, typ: typeInt32, i32: []int32{1}}, q([]int{1, 1}, make([]int8, 1)), q([]int{1, 2}, make([]int8, 2)),
	}}
	if err := bad.prepare(&operator{code: opSplitV, in: []int{0, 1, 2}, out: []int{3, 4}}); err == nil {
		t.Fatal("falsche Größen angenommen")
	}
	bad.t[1].i32 = []int32{1, 3}
	bad.t[4] = &tensor{shape: []int{1, 3}, typ: typeInt8, i8: make([]int8, 3), scale: []float32{1}, zp: []int64{0}}
	if err := bad.prepare(&operator{code: opSplitV, in: []int{0, 1, 2}, out: []int{3, 4}}); err == nil {
		t.Fatal("andere Quantisierung angenommen")
	}
}
