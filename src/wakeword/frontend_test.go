package wakeword

import (
	"bufio"
	"encoding/binary"
	"os"
	"strconv"
	"strings"
	"testing"
)

// ref liest eine Referenzdatei: Merkmale je 10 ms ("f ...") und je Modellschritt die Ausgabe des vollverbundenen
// Layers und die Wahrscheinlichkeit ("o fc prob"), erzeugt mit pymicro-features und den Referenz-Kernels von LiteRT.
type ref struct {
	feats [][]uint16
	fc    []int8
	prob  []uint8
}

func loadRef(t *testing.T, name string) ref {
	fh, err := os.Open("testdata/" + name + ".ref")
	if err != nil {
		t.Fatal(err)
	}
	defer fh.Close()
	var r ref
	sc := bufio.NewScanner(fh)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		switch {
		case len(f) > 0 && f[0] == "f":
			row := make([]uint16, len(f)-1)
			for i, s := range f[1:] {
				v, _ := strconv.Atoi(s)
				row[i] = uint16(v)
			}
			r.feats = append(r.feats, row)
		case len(f) == 3 && f[0] == "o":
			a, _ := strconv.Atoi(f[1])
			b, _ := strconv.Atoi(f[2])
			r.fc, r.prob = append(r.fc, int8(a)), append(r.prob, uint8(b))
		}
	}
	return r
}

func loadWav(t *testing.T, name string) []int16 {
	b, err := os.ReadFile("testdata/" + name + ".wav")
	if err != nil {
		t.Fatal(err)
	}
	i := strings.Index(string(b), "data")
	if i < 0 {
		t.Fatalf("%s: kein data-Block", name)
	}
	b = b[i+8:]
	s := make([]int16, len(b)/2)
	for i := range s {
		s[i] = int16(binary.LittleEndian.Uint16(b[2*i:]))
	}
	return s
}

func features(s []int16) [][]uint16 {
	f := NewFrontend()
	var out [][]uint16
	for len(s) >= StepSamples {
		feat, n := f.Process(s[:StepSamples])
		s = s[n:]
		if feat != nil {
			out = append(out, append([]uint16(nil), feat...))
		}
	}
	return out
}

var refFiles = []string{"hey_jarvis_1", "hey_jarvis_3", "okay_nabu_1", "speech"}

// Die Merkmale stimmen Bit für Bit mit dem Micro-Frontend überein.
func TestFrontendMatchesReference(t *testing.T) {
	for _, name := range refFiles {
		want := loadRef(t, name).feats
		got := features(loadWav(t, name))
		if len(got) != len(want) {
			t.Fatalf("%s: %d Merkmale, erwartet %d", name, len(got), len(want))
		}
		bad := 0
		for i := range want {
			bad += diffRow(t, name, i, got[i], want[i], bad)
		}
		if bad > 0 {
			t.Errorf("%s: %d abweichende Werte", name, bad)
		}
	}
}

func diffRow(t *testing.T, name string, i int, got, want []uint16, before int) int {
	n := 0
	for c := range want {
		if got[c] != want[c] {
			if before+n < 5 {
				t.Errorf("%s: Schritt %d Kanal %d: %d, erwartet %d", name, i, c, got[c], want[c])
			}
			n++
		}
	}
	return n
}
