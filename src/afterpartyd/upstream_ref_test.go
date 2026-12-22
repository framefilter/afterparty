package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// Bis Afterparty eine eigene Adresse hat, nennt der Lautsprecher nach außen keine (weder die des Originals noch eine
// andere): Kennung bei radio-browser und Zuschreibung im Satelliten.
func TestNoProjectURLAtRuntime(t *testing.T) {
	if radioBrowserUA != "Afterparty/1.0" {
		t.Fatalf("Kennung bei radio-browser: %q", radioBrowserUA)
	}
	a := newTestApp(t, "2026-12-22 12:00:00")
	v := newVoice(a.app)
	b, _ := json.Marshal(v.info())
	if strings.Contains(string(b), "github.com") || strings.Contains(string(b), "http") {
		t.Fatalf("Satellit nennt eine Adresse: %s", b)
	}
}
