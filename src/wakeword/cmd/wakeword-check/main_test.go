package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func modelDir(t *testing.T, name, phrase string, model []byte) string {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, name+".tflite"), model, 0o644)
	os.WriteFile(filepath.Join(dir, name+".json"), []byte(`{"type":"micro","wake_word":"`+phrase+`","model":"`+name+
		`.tflite","version":2,"micro":{"probability_cutoff":0.97,"sliding_window_size":5}}`), 0o644)
	return dir
}

// Ein geladenes Modell gilt als fremde Eingabe: nur eines, das lädt, läuft und die Beispiele richtig erkennt, kommt
// ins Paket.
func TestCheckRefusesBadModels(t *testing.T) {
	good, err := os.ReadFile("../../testdata/hey_jarvis.tflite")
	if err != nil {
		t.Fatal(err)
	}
	clips := "../../testdata"
	if _, err := check(modelDir(t, "hey_jarvis", "Hey Jarvis", good), "hey_jarvis", clips); err != nil {
		t.Fatalf("gutes Modell abgewiesen: %v", err)
	}
	cut := good[:len(good)/2]
	flip := append([]byte(nil), good...)
	for i := 2000; i < len(flip); i += 97 {
		flip[i] ^= 0x5a
	}
	for name, c := range map[string]struct {
		dir, word string
	}{
		"abgeschnitten":     {modelDir(t, "hey_jarvis", "Hey Jarvis", cut), "hey_jarvis"},
		"verfälscht":        {modelDir(t, "hey_jarvis", "Hey Jarvis", flip), "hey_jarvis"},
		"kein Modell":       {modelDir(t, "hey_jarvis", "Hey Jarvis", []byte("<html>")), "hey_jarvis"},
		"falsches Wort":     {modelDir(t, "okay_nabu", "Okay Nabu", good), "okay_nabu"},
		"ohne Beschreibung": {t.TempDir(), "hey_jarvis"},
	} {
		if _, err := check(c.dir, c.word, clips); err == nil {
			t.Errorf("%s: angenommen", name)
		} else if strings.Contains(err.Error(), "panic") {
			t.Errorf("%s: %v", name, err)
		}
	}
}
