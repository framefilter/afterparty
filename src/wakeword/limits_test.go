package wakeword

import (
	"errors"
	"os"
	"runtime"
	"testing"
)

// withLimits: Grenzen für einen Test, danach wieder die üblichen.
func withLimits(t *testing.T, l Limits) {
	old := limits
	limits = l
	t.Cleanup(func() { limits = old })
}

// Die Grenzen gelten für das ganze Modell: Jede einzelne unter den Wert des Prüfmodells gesenkt lässt es abweisen,
// mit der Angabe, welche Grenze es war (für die Meldung an den Besitzer). Gemessen an den Modellen von ESPHome und
// aus dem Tater-Katalog: höchstens 64 KB, 2 Teilgraphen, 106 Tensoren, 67 Operationen, 12 Variablen, 55 193
// Elemente, 26 080 Multiplikationen je Schritt.
func TestLoadLimits(t *testing.T) {
	b, err := os.ReadFile("testdata/hey_jarvis.tflite")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Load(b); err != nil {
		t.Fatalf("Prüfmodell mit den üblichen Grenzen: %v", err)
	}
	for _, c := range []struct {
		what string
		set  func(*Limits)
	}{
		{"file size", func(l *Limits) { l.FileBytes = len(b) - 1 }},
		{"subgraphs", func(l *Limits) { l.Subgraphs = 1 }},
		{"tensors", func(l *Limits) { l.Tensors = 50 }},
		{"operators", func(l *Limits) { l.Operators = 40 }},
		{"elements", func(l *Limits) { l.Elements = 30000 }},
		{"variables", func(l *Limits) { l.Variables = 4 }},
		{"cost", func(l *Limits) { l.Cost = 10000 }},
	} {
		l := DefaultLimits
		c.set(&l)
		withLimits(t, l)
		_, err := Load(b)
		var le *LimitError
		if !errors.As(err, &le) || le.What != c.what {
			t.Errorf("%s: %v", c.what, err)
		}
	}
	if DefaultLimits.FileBytes < 512<<10 || DefaultLimits.Cost < 4*26080 || DefaultLimits.Tensors < 4*106 {
		t.Fatalf("Grenzen zu eng für die gemessenen Modelle: %+v", DefaultLimits)
	}
}

// Die Elemente aller Tensoren werden gezählt, bevor Speicher für sie reserviert wird: ein abgewiesenes Modell
// belegt fast nichts.
func TestLoadCountsBeforeAllocating(t *testing.T) {
	b, _ := os.ReadFile("testdata/hey_jarvis.tflite")
	l := DefaultLimits
	l.Elements = 1000
	withLimits(t, l)
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	_, err := Load(b)
	runtime.ReadMemStats(&after)
	var le *LimitError
	if !errors.As(err, &le) || le.What != "elements" {
		t.Fatalf("nicht abgewiesen: %v", err)
	}
	if got := after.TotalAlloc - before.TotalAlloc; got > 20000 {
		t.Fatalf("abgewiesenes Modell hat %d Bytes belegt (die Tensoren hätten 34 926 Elemente)", got)
	}
}
