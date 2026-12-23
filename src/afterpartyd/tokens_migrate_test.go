package main

import (
	"os"
	"path/filepath"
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
		fresh, _, _ := ts.Create("Skript", "read")
		st = loadStore(p)
		migrateAPIKeys(st, ts)
		if loadTokens(filepath.Join(dir, "tokens.json")).Check(fresh) == "" {
			t.Errorf("Anbindung %q: neuer Schlüssel nach dem nächsten Start weg", c.link)
		}
	}
}
