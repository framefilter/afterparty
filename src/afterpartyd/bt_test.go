package main

import (
	"os"
	"path/filepath"
	"testing"
)

// Die Länge des Kopplungsfensters kommt von btagent (Zustandsdatei) und geht unverändert in den Status: die
// Weboberfläche nennt sie auf dem Knopf, statt eine Dauer fest im Text zu haben.
func TestBTStateWindow(t *testing.T) {
	f := filepath.Join(t.TempDir(), "bt.json")
	old := btStateFile
	btStateFile = f
	t.Cleanup(func() { btStateFile = old })
	os.WriteFile(f, []byte(`{"open":true,"until":1800000300,"window":300}`), 0o644)
	if s := readBT(); !s.Open || s.Until != 1800000300 || s.Window != 300 {
		t.Fatalf("Zustand %+v", s)
	}
}
