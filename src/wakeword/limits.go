package wakeword

import (
	"fmt"
	"math"
)

// Limits: Obergrenzen für ein ganzes Modell, auch für Dateien von außen (eigene Modelle des Besitzers, aus Home
// Assistant oder einem Link). Go kann einen Speichermangel nicht abfangen: die Elemente aller Tensoren werden deshalb
// gezählt, bevor Speicher für sie reserviert wird. Cost: Multiplikationen je Modellschritt (Faltungen und
// vollverbundene Schichten), damit ein Modell, das "geht", nicht Sekunden je Schritt braucht. Gemessen an den
// Modellen von ESPHome und aus dem Tater-Katalog (Dezember 2026): höchstens 64 KB, 2 Teilgraphen, 106 Tensoren,
// 67 Operationen, 12 Variablen, 55 193 Elemente, 26 080 Multiplikationen; die Grenzen lassen etwa das Vier- bis
// Achtfache.
type Limits struct {
	FileBytes int
	Subgraphs int
	Tensors   int // alle Teilgraphen zusammen
	Operators int
	Elements  int // int8-gleich: int32 zählt vierfach
	Variables int // VAR_HANDLE (jede hält eine Kopie eines Tensors)
	Cost      int
}

var DefaultLimits = Limits{FileBytes: 512 << 10, Subgraphs: 4, Tensors: 512, Operators: 256, Elements: 1 << 20,
	Variables: 64, Cost: 1 << 17}

var limits = DefaultLimits

// LimitError: das Modell überschreitet eine Grenze (What: "file size", "tensors", ... wie die Felder von Limits).
type LimitError struct {
	What       string
	Value, Max int
}

func (e *LimitError) Error() string {
	return fmt.Sprintf("model %s %d exceeds the limit of %d", e.What, e.Value, e.Max)
}

func over(what string, v, max int) error {
	if v > max {
		return &LimitError{What: what, Value: v, Max: max}
	}
	return nil
}

// elemWeight: Bytes je Element eines Tensortyps (unbekannte Typen weist parseTensor ab).
func elemWeight(typ int) int {
	switch typ {
	case typeInt32:
		return 4
	case typeResource:
		return 0
	}
	return 1
}

// countModel: Teilgraphen, Tensoren, Operationen, Elemente und Variablen, nur aus den Formen (ohne Daten).
func countModel(subgraphs []table, codes []int) error {
	if err := over("subgraphs", len(subgraphs), limits.Subgraphs); err != nil {
		return err
	}
	tensors, ops, elems, vars := 0, 0, 0, 0
	for _, sg := range subgraphs {
		ts, opt := sg.tables(0), sg.tables(3)
		tensors, ops = tensors+len(ts), ops+len(opt)
		if err := over("tensors", tensors, limits.Tensors); err != nil {
			return err
		}
		if err := over("operators", ops, limits.Operators); err != nil {
			return err
		}
		for _, t := range ts {
			shape := t.ints(0)
			if !validShape(shape) {
				return errModel
			}
			n := 1
			for _, d := range shape {
				n *= d
			}
			if elems += n * elemWeight(int(t.u8(1, 0))); elems > limits.Elements {
				return over("elements", elems, limits.Elements)
			}
		}
		for _, o := range opt {
			if ci := int(uint32(o.i32(0, 0))); ci < len(codes) && codes[ci] == opVarHandle {
				vars++
			}
		}
	}
	return over("variables", vars, limits.Variables)
}

// cost: Multiplikationen je Durchlauf aller Teilgraphen (nach prepare: Formen geprüft).
func (m *Model) cost() int {
	c := int64(0) // int has 32 bits on the speaker: the product of a large model would wrap around to a small one
	for _, g := range m.g {
		for _, op := range g.ops {
			switch op.code {
			case opConv2D:
				w := g.t[op.in[1]].shape
				c += mul(g.t[op.out[0]].size(), w[1], w[2], w[3])
			case opDepthwise:
				w := g.t[op.in[1]].shape
				c += mul(g.t[op.out[0]].size(), w[1], w[2])
			case opFullyConn:
				w := g.t[op.in[1]].shape
				c += mul(g.t[op.out[0]].size(), w[len(w)-1])
			}
			if c > int64(limits.Cost) {
				return int(min(c, math.MaxInt32))
			}
		}
	}
	return int(c)
}

// mul: product of sizes, at most MaxInt32 (so that a sum of them cannot overflow either).
func mul(n ...int) int64 {
	p := int64(1)
	for _, v := range n {
		if p *= int64(v); p > math.MaxInt32 {
			return math.MaxInt32
		}
	}
	return p
}
