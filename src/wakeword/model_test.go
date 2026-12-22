package wakeword

import (
	"os"
	"testing"
)

func loadModel(t *testing.T) *Model {
	b, err := os.ReadFile("testdata/hey_jarvis.tflite")
	if err != nil {
		t.Fatal(err)
	}
	m, err := Load(b)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// Der Interpreter rechnet wie die Referenz-Kernels von LiteRT: Ausgabe des vollverbundenen Layers exakt, die
// Wahrscheinlichkeit nach dem Sigmoid auf 1/256 genau.
func TestModelMatchesReference(t *testing.T) {
	m := loadModel(t)
	for _, name := range refFiles {
		r := loadRef(t, name)
		m.Reset()
		st := m.Stride()
		in := make([]int8, st*Channels)
		step := 0
		for k := 0; k+st <= len(r.feats); k += st {
			for i := range st {
				for c := range Channels {
					in[i*Channels+c] = m.quantizeFeature(r.feats[k+i][c])
				}
			}
			p, err := m.Invoke(in)
			if err != nil {
				t.Fatal(err)
			}
			fc := m.g[0].t[67].i8[0]
			if fc != r.fc[step] || absDiff(p, r.prob[step]) > 1 {
				t.Fatalf("%s Schritt %d: fc %d p %d, erwartet fc %d p %d", name, step, fc, p, r.fc[step], r.prob[step])
			}
			step++
		}
		if step != len(r.prob) {
			t.Fatalf("%s: %d Schritte, erwartet %d", name, step, len(r.prob))
		}
	}
}

func absDiff(a, b uint8) uint8 {
	if a > b {
		return a - b
	}
	return b - a
}

// Eine kaputte oder fremde Datei ergibt einen Fehler, keinen Absturz.
func TestLoadRejectsGarbage(t *testing.T) {
	b, _ := os.ReadFile("testdata/hey_jarvis.tflite")
	for _, bad := range [][]byte{nil, {1, 2, 3}, b[:len(b)/2], append([]byte{0xff, 0xff, 0xff, 0x7f}, b[4:]...)} {
		if _, err := Load(bad); err == nil {
			t.Errorf("Länge %d ohne Fehler geladen", len(bad))
		}
	}
}
