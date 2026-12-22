package wakeword

import (
	"os"
	"testing"
)

// feedBlocks: Samples in Mikrofonblöcken (1024) an f; Index des ersten Blocks mit Treffer, sonst -1.
func feedBlocks(s []int16, f func([]int16) bool) int {
	for i := 0; len(s) > 0; i++ {
		n := min(len(s), 1024)
		if f(s[:n]) {
			return i
		}
		s = s[n:]
	}
	return -1
}

// Zwei Wörter an einem Frontend: jedes Modell entscheidet wie allein (derselbe Block), das andere schlägt nicht an,
// und nach einem Treffer beginnt das andere von vorn, ohne das gemeinsame Frontend zurückzusetzen.
func TestGroupSharesFrontend(t *testing.T) {
	b, err := os.ReadFile("testdata/hey_jarvis.tflite")
	if err != nil {
		t.Fatal(err)
	}
	mk := func(name string, cutoff float64, window int) *Detector {
		d, err := NewDetector(name, b, cutoff, window)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	silence := make([]int16, SampleRate)
	for _, name := range []string{"hey_jarvis_1", "hey_jarvis_3", "okay_nabu_1", "speech"} {
		s := append(append(append([]int16(nil), silence...), loadWav(t, name)...), silence[:SampleRate/2]...)
		alone := mk("hey_jarvis", 0.97, 5)
		want := feedBlocks(s, func(x []int16) bool { hit, _ := alone.Feed(x); return hit })
		g := NewGroup(mk("never", 0.999, 100), mk("hey_jarvis", 0.97, 5))
		var who *Detector
		got := feedBlocks(s, func(x []int16) bool { d, err := g.Feed(x); who = d; return err == nil && d != nil })
		if got != want || (want >= 0 && who.Name != "hey_jarvis") {
			t.Fatalf("%s: Gruppe Block %d (%v), allein Block %d", name, got, who, want)
		}
	}
}
