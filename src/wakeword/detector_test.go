package wakeword

import (
	"os"
	"testing"
)

// Die Beispiele von "Hey Jarvis" werden erkannt, andere Wörter und Sprache nicht.
func TestDetectorHeyJarvis(t *testing.T) {
	b, err := os.ReadFile("testdata/hey_jarvis.tflite")
	if err != nil {
		t.Fatal(err)
	}
	d, err := NewDetector("hey_jarvis", b, 0.97, 5)
	if err != nil {
		t.Fatal(err)
	}
	silence := make([]int16, SampleRate) // 1 s Ruhe vorweg: Aufwärmen wie im Betrieb
	for name, want := range map[string]bool{"hey_jarvis_1": true, "hey_jarvis_3": true, "okay_nabu_1": false, "speech": false} {
		d.Reset()
		d.Feed(silence)
		got := false
		s := append(loadWav(t, name), silence[:SampleRate/2]...) // danach Ruhe, wie gesprochen
		peak := 0.0
		for len(s) > 0 { // in Blöcken wie vom Mikrofon (1024 Samples)
			n := min(len(s), 1024)
			hit, err := d.Feed(s[:n])
			if err != nil {
				t.Fatal(err)
			}
			got = got || hit
			peak = max(peak, d.Last)
			s = s[n:]
		}
		if got != want {
			t.Errorf("%s: erkannt %v (Höchstwert %.3f), erwartet %v", name, got, peak, want)
		}
		// fürs Protokoll: Mittel beim Treffer (über der Schwelle) und die Einstellung
		if c, w := d.Setting(); want && (d.HitP <= 0.97 || d.HitP > 1 || c != 0.97 || w != 5) {
			t.Errorf("%s: beim Treffer p=%.3f, Einstellung %.2f/%d", name, d.HitP, c, w)
		}
	}
}

// Entscheidung wie ESPHome (micro_wake_word): Schwelle als uint8 int(cutoff*255), Treffer bei Summe der letzten
// Fenster-Werte > Schwelle*Fenster; Fenster beginnt mit Nullen; nach Start oder Treffer 100 Merkmalsschritte Pause,
// die nur zählen, solange der letzte Wert unter der Schwelle liegt.
func TestDecisionLikeESPHome(t *testing.T) {
	d := &Detector{cutoffQ: 247, window: 5} // int(0,97*255)
	d.resetProbs()
	feed := func(p uint8, n int) (hit bool) {
		for range n {
			if d.decide(p, true) {
				hit = true
			}
		}
		return
	}
	if feed(0, 99) || feed(250, 1) {
		t.Fatal("Treffer in der Pause nach dem Start")
	}
	d.resetProbs()
	feed(0, 100)
	// 247 ist die Schwelle (int(0,97*255)); Mittel 247 reicht nicht, 247,2 schon
	if feed(247, 5) {
		t.Fatal("Mittel gleich der Schwelle zählt nicht")
	}
	if !feed(248, 1) {
		t.Fatal("Summe 1236 > 1235 nicht erkannt")
	}
	if want := 1236.0 / 5 / 255; d.HitP != want || d.Last != 0 {
		t.Fatalf("Mittel beim Treffer %v (erwartet %v), danach %v", d.HitP, want, d.Last)
	}
	// nach dem Treffer: Fenster leer, Pause zählt nur bei Werten unter der Schwelle
	if feed(255, 200) {
		t.Fatal("Treffer, obwohl die Wahrscheinlichkeit nach dem Treffer nie unter die Schwelle fiel")
	}
	if feed(0, 100) || !feed(255, 5) {
		t.Fatal("nach der Pause kein neuer Treffer")
	}
}
