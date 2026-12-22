package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// B7: was auf /data hochgeladen wird (eigene Töne, Ersatz für Klänge, Aktivierungswörter, eine Sicherung zum
// Zurückspielen), lässt die Reserve frei; sonst ließen sich danach Einstellungen und Zustand nicht mehr speichern.
func TestUploadsKeepDataReserve(t *testing.T) {
	oldDir, oldFree := dataDir, dataFree
	dataDir = t.TempDir()
	free := int64(updateReserve + 64<<10) // knapp über der Reserve
	dataFree = func() (int64, bool) { return free, true }
	t.Cleanup(func() { dataDir, dataFree = oldDir, oldFree })

	err := replaceTone("alarm", sineWAV(22050, 1, 16, 3, 500))
	if err == nil || !strings.Contains(english(err), "stay free for settings") {
		t.Fatalf("eigener Ton trotz knappem Platz: %v", englishErr{err})
	}
	if _, e := os.Stat(filepath.Join(soundDir(), "tone-alarm.wav")); e == nil {
		t.Fatal("Datei trotzdem geschrieben")
	}
	_, err = restoreBackup(bytes.NewReader(mkTarGz(t, map[string]string{"config": strings.Repeat("x", 200<<10)})))
	if err == nil || !strings.Contains(english(err), "stay free for settings") {
		t.Fatalf("Sicherung trotz knappem Platz zurückgespielt: %v", englishErr{err})
	}
	if err := wakeRoom(filepath.Join(dataDir, "x"), 100<<10); err == nil || !strings.Contains(english(err), "stay free for settings") {
		t.Fatalf("Aktivierungswort: %v", englishErr{err})
	}

	free = 100 << 20
	if err := replaceTone("alarm", sineWAV(22050, 1, 16, 3, 500)); err != nil {
		t.Fatalf("genug Platz: %v", err)
	}
}
