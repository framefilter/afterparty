package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Umzug auf "nur ESPHome": Hatte Home Assistant den Lautsprecher über ESPHome angebunden, waren API-Schlüssel aus;
// sie leben nicht still wieder auf, sondern sind weg. Mit der alten Anbindung galten sie und bleiben. Danach steht die
// Datei im neuen Stand: neue Schlüssel überstehen den nächsten Start.
func TestMigrateAPIKeys(t *testing.T) {
	for _, c := range []struct {
		link string
		keep bool
	}{{"esphome", false}, {"legacy", true}, {"", true}} {
		dir := t.TempDir()
		p := filepath.Join(dir, "afterpartyd.json")
		os.WriteFile(p, []byte(`{"setupDone":true,"homeAssistant":{"url":"http://192.0.2.7:8123","link":"`+c.link+`"}}`), 0o600)
		ts := loadTokens(filepath.Join(dir, "tokens.json"))
		old, _, _ := ts.Create("Home Assistant", "full")
		st := loadStore(p)
		migrateAPIKeys(st, ts)
		if kept := loadTokens(filepath.Join(dir, "tokens.json")).Check(old) != ""; kept != c.keep {
			t.Errorf("Anbindung %q: Schlüssel behalten %v, erwartet %v", c.link, kept, c.keep)
		}
		if b, _ := os.ReadFile(p); strings.Contains(string(b), "apiKeysPurge") {
			t.Errorf("Anbindung %q: Markierung bleibt in der Datei: %s", c.link, b)
		}
		fresh, _, _ := ts.Create("Skript", "read")
		st = loadStore(p)
		migrateAPIKeys(st, ts)
		if loadTokens(filepath.Join(dir, "tokens.json")).Check(fresh) == "" {
			t.Errorf("Anbindung %q: neuer Schlüssel nach dem nächsten Start weg", c.link)
		}
	}
}

// Lässt sich das Entfernen nicht speichern, bleibt es offen (fail closed): Die alten Schlüssel gelten nicht, auch nicht
// nach einem späteren Speichern der Einstellungen, neue lassen sich nicht anlegen, und der nächste Start entfernt sie.
// Erst danach ist die Markierung aus der Datei.
func TestMigrateAPIKeysSaveFails(t *testing.T) {
	dir := t.TempDir()
	p, tp := filepath.Join(dir, "afterpartyd.json"), filepath.Join(dir, "tokens.json")
	os.WriteFile(p, []byte(`{"setupDone":true,"homeAssistant":{"url":"http://192.0.2.7:8123","link":"esphome"}}`), 0o600)
	old, _, _ := loadTokens(tp).Create("Home Assistant", "full")
	os.MkdirAll(tp+".new/x", 0o700) // writePrivate scheitert (auch als root): os.Remove leert kein Verzeichnis
	st, ts := loadStore(p), loadTokens(tp)
	migrateAPIKeys(st, ts)
	if ts.Check(old) != "" {
		t.Fatal("alter Schlüssel gilt nach gescheitertem Entfernen")
	}
	if _, _, err := ts.Create("neu", "read"); err == nil {
		t.Fatal("neuer Schlüssel angelegt, solange das Entfernen offen ist")
	}
	st.Update(func(*Settings) {}) // wie adoptConfigTimezone: speichert die Einstellungen
	if b, _ := os.ReadFile(p); !strings.Contains(strings.ReplaceAll(string(b), " ", ""), `"apiKeysPurge":true`) {
		t.Fatalf("Markierung nicht in der Datei: %s", b)
	}
	st, ts = loadStore(p), loadTokens(tp)
	migrateAPIKeys(st, ts)
	if ts.Check(old) != "" {
		t.Fatal("nach dem Neustart gilt der alte Schlüssel")
	}
	os.RemoveAll(tp + ".new")
	st, ts = loadStore(p), loadTokens(tp)
	migrateAPIKeys(st, ts)
	if loadTokens(tp).Check(old) != "" {
		t.Fatal("Start mit speicherbarer Datei: alter Schlüssel noch da")
	}
	if b, _ := os.ReadFile(p); strings.Contains(string(b), "apiKeysPurge") {
		t.Fatalf("Markierung nach dem Entfernen noch in der Datei: %s", b)
	}
	if _, _, err := ts.Create("neu", "read"); err != nil {
		t.Fatalf("neuer Schlüssel nach dem Entfernen: %v", err)
	}
}
