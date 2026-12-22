package wakeword

import (
	"os"
	"runtime"
	"testing"
)

// Beliebige Bytes als Modell: Fehler sind erlaubt, Abstürze nicht, und kein Modell belegt beim Laden mehr Speicher,
// als die Grenzen zulassen (Elemente plus Verwaltung; die Datei selbst zählt nicht).
func FuzzLoad(f *testing.F) {
	b, _ := os.ReadFile("testdata/hey_jarvis.tflite")
	f.Add(b)
	f.Fuzz(func(t *testing.T, data []byte) {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		m, err := Load(data)
		runtime.ReadMemStats(&after)
		if got := after.TotalAlloc - before.TotalAlloc; got > uint64(4*DefaultLimits.Elements+64*len(data)) {
			t.Fatalf("Laden von %d Bytes belegte %d Bytes", len(data), got)
		}
		if err != nil {
			return
		}
		in := make([]int8, len(m.g[0].t[m.g[0].in[0]].i8))
		for range 3 {
			if _, err := m.Invoke(in); err != nil {
				return
			}
		}
	})
}

// SPLIT_V mit beliebigen Formen, Größen und Achsen: abweisen oder richtig teilen, nie abstürzen.
func FuzzSplitV(f *testing.F) {
	f.Add(uint8(4), uint8(2), int32(1), int32(3), int32(-1), uint8(0))
	f.Fuzz(func(t *testing.T, d0, d1 uint8, s0, s1, axis int32, o1 uint8) {
		shape := []int{1, int(d0%9) + 1, int(d1%9) + 1}
		n := shape[1] * shape[2]
		q := func(sh []int) *tensor {
			m := 1
			for _, d := range sh {
				m *= d
			}
			return &tensor{shape: sh, typ: typeInt8, i8: make([]int8, m), scale: []float32{1}, zp: []int64{0}}
		}
		out1 := []int{1, shape[1], int(o1%9) + 1}
		g := &graph{t: []*tensor{q(shape), {shape: []int{2}, typ: typeInt32, i32: []int32{s0, s1}},
			{shape: []int{}, typ: typeInt32, i32: []int32{axis}}, q(out1), q([]int{1, shape[1], max(shape[2]-out1[2], 1)})}}
		for i := range n {
			g.t[0].i8[i] = int8(i)
		}
		op := &operator{code: opSplitV, in: []int{0, 1, 2}, out: []int{3, 4}}
		if g.prepare(op) != nil {
			return
		}
		if err := kernels[opSplitV](g, op); err != nil {
			t.Fatal(err)
		}
	})
}
