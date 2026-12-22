package wakeword

import (
	"encoding/binary"
	"errors"
	"math"
)

// Kleinster Leser für das FlatBuffers-Format der .tflite-Dateien: nur Tabellen, Skalare, Vektoren und Zeichenketten.
// Jeder Zugriff prüft die Grenzen; eine kaputte Datei ergibt einen Fehler, keinen Absturz.

var errModel = errors.New("Modelldatei beschädigt")

type fb struct {
	b   []byte
	err error
}

type table struct {
	f   *fb
	pos int
}

func (f *fb) u32(p int) uint32 {
	if p < 0 || p+4 > len(f.b) {
		f.err = errModel
		return 0
	}
	return binary.LittleEndian.Uint32(f.b[p:])
}

func (f *fb) u16(p int) uint16 {
	if p < 0 || p+2 > len(f.b) {
		f.err = errModel
		return 0
	}
	return binary.LittleEndian.Uint16(f.b[p:])
}

func (f *fb) root() table { return table{f, int(f.u32(0))} }

// field: Lage des Felds slot in der Tabelle, 0 wenn nicht gesetzt.
func (t table) field(slot int) int {
	if t.f == nil {
		return 0
	}
	vt := t.pos - int(int32(t.f.u32(t.pos)))
	vtSize := int(t.f.u16(vt))
	if 4+2*slot >= vtSize {
		return 0
	}
	off := int(t.f.u16(vt + 4 + 2*slot))
	if off == 0 {
		return 0
	}
	return t.pos + off
}

func (t table) i32(slot int, def int32) int32 {
	if p := t.field(slot); p != 0 {
		return int32(t.f.u32(p))
	}
	return def
}

func (t table) u8(slot int, def uint8) uint8 {
	if p := t.field(slot); p != 0 {
		if p >= len(t.f.b) {
			t.f.err = errModel
			return def
		}
		return t.f.b[p]
	}
	return def
}

// table: verschachtelte Tabelle; leere Tabelle (f nil), wenn nicht gesetzt.
func (t table) table(slot int) table {
	p := t.field(slot)
	if p == 0 {
		return table{}
	}
	return table{t.f, p + int(t.f.u32(p))}
}

// vec: Anfang und Länge eines Vektors.
func (t table) vec(slot int) (start, n int) {
	p := t.field(slot)
	if p == 0 {
		return 0, 0
	}
	v := p + int(t.f.u32(p))
	n = int(t.f.u32(v))
	if n < 0 || v+4+n > len(t.f.b) {
		t.f.err = errModel
		return 0, 0
	}
	return v + 4, n
}

func (t table) bytes(slot int) []byte {
	s, n := t.vec(slot)
	if n == 0 {
		return nil
	}
	return t.f.b[s : s+n]
}

func (t table) str(slot int) string { return string(t.bytes(slot)) }

func (t table) ints(slot int) []int {
	s, n := t.vec(slot)
	if s+4*n > len(t.f.b) {
		t.f.err = errModel
		return nil
	}
	out := make([]int, n)
	for i := range out {
		out[i] = int(int32(t.f.u32(s + 4*i)))
	}
	return out
}

func (t table) floats(slot int) []float32 {
	s, n := t.vec(slot)
	if s+4*n > len(t.f.b) {
		t.f.err = errModel
		return nil
	}
	out := make([]float32, n)
	for i := range out {
		out[i] = math.Float32frombits(t.f.u32(s + 4*i))
	}
	return out
}

func (t table) longs(slot int) []int64 {
	s, n := t.vec(slot)
	if s+8*n > len(t.f.b) {
		t.f.err = errModel
		return nil
	}
	out := make([]int64, n)
	for i := range out {
		out[i] = int64(binary.LittleEndian.Uint64(t.f.b[s+8*i:]))
	}
	return out
}

func (t table) tables(slot int) []table {
	s, n := t.vec(slot)
	if s+4*n > len(t.f.b) {
		t.f.err = errModel
		return nil
	}
	out := make([]table, n)
	for i := range out {
		p := s + 4*i
		out[i] = table{t.f, p + int(t.f.u32(p))}
	}
	return out
}
