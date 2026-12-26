package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// Bis Afterparty eine eigene Adresse hat, nennt der Lautsprecher nach außen keine (weder die des Originals noch eine
// andere): Kennung bei radio-browser und Geräteinfo der ESPHome-API.
func TestNoProjectURLAtRuntime(t *testing.T) {
	if radioBrowserUA != "Afterparty/1.0" {
		t.Fatalf("Kennung bei radio-browser: %q", radioBrowserUA)
	}
	a := newTestApp(t, "2026-12-22 12:00:00")
	s := &esphomeSvc{a: a.app, mac: "02:00:00:00:00:01"}
	b, _ := json.Marshal([]any{s.DeviceInfo(), s.txt(true)})
	if strings.Contains(string(b), "github.com") || strings.Contains(string(b), "http") {
		t.Fatalf("Gerät nennt eine Adresse: %s", b)
	}
}
