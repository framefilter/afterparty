package main

import (
	"bytes"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Eine Einstellungsdatei, die sich nicht lesen lässt, kostet nie still alle Wecker: sie bleibt als .bad erhalten,
// die letzte gute Kopie (.prev) springt ein, und es wird protokolliert.
func TestSettingsUnreadableKeepsAlarms(t *testing.T) {
	good := `{"setupDone":true,"timezone":"Europe/Berlin","alarms":[{"id":"a","name":"Arbeit","time":"06:30","enabled":true}]}`
	broken := `{"setupDone":true,"timezone":"Europe/Berlin","alarms":[{"id":"a","name":"Arbeit","time":"06:30","enabled":true},{"id":"b","na`
	var out bytes.Buffer
	log.SetOutput(&out)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	for _, withPrev := range []bool{true, false} {
		p := filepath.Join(t.TempDir(), "afterpartyd.json")
		if withPrev {
			os.WriteFile(p, []byte(good), 0o600)
			loadStore(p) // guter Start: legt die Kopie an
		}
		os.WriteFile(p, []byte(broken), 0o600)
		st := loadStore(p)
		if b, _ := os.ReadFile(p + ".bad"); string(b) != broken {
			t.Fatalf("prev=%v: unlesbare Datei nicht als .bad erhalten", withPrev)
		}
		if !strings.Contains(out.String(), "Settings") || !strings.Contains(out.String(), ".bad") {
			t.Fatalf("prev=%v: nicht protokolliert: %s", withPrev, out.String())
		}
		if withPrev && (len(st.Snapshot().Alarms) != 1 || !st.Snapshot().SetupDone) {
			t.Fatalf("letzte gute Kopie nicht genommen: %+v", st.Snapshot().Alarms)
		}
		if !withPrev && len(st.Snapshot().Alarms) != 0 {
			t.Fatal("ohne Kopie: Vorgaben erwartet")
		}
	}
}

// Ein Feld mit falschem Typ (etwa nach einem Rückfall auf eine ältere Version) kostet nur dieses Feld.
func TestSettingsWrongFieldTypeKeepsTheRest(t *testing.T) {
	p := filepath.Join(t.TempDir(), "afterpartyd.json")
	os.WriteFile(p, []byte(`{"setupDone":true,"timezone":"Europe/Berlin","alarms":[{"id":"a","name":"Arbeit","time":"06:30","enabled":true,"snoozeMin":"9"}],"timers":[]}`), 0o600)
	st := loadStore(p)
	if a := st.Snapshot().Alarms; len(a) != 1 || a[0].Name != "Arbeit" || !st.Snapshot().SetupDone {
		t.Fatalf("Wecker bei einem falschen Feldtyp verloren: %+v", a)
	}
}

// Die letzte gute Kopie folgt dem Speichern, höchstens alle 10 Minuten.
func TestSettingsPrevFollowsSaves(t *testing.T) {
	p := filepath.Join(t.TempDir(), "afterpartyd.json")
	st := loadStore(p)
	now := time.Date(2026, 10, 1, 6, 0, 0, 0, time.UTC)
	st.now = func() time.Time { return now }
	st.Update(func(s *Settings) { s.Alarms = []Alarm{{ID: "a", Name: "Eins", Time: "06:30"}} })
	if b, _ := os.ReadFile(p + ".prev"); !strings.Contains(string(b), "Eins") {
		t.Fatal("erste Speicherung ohne Kopie")
	}
	now = now.Add(time.Minute)
	st.Update(func(s *Settings) { s.Alarms[0].Name = "Zwei" })
	if b, _ := os.ReadFile(p + ".prev"); !strings.Contains(string(b), "Eins") {
		t.Fatal("Kopie öfter als alle 10 Minuten geschrieben")
	}
	now = now.Add(10 * time.Minute)
	st.Update(func(s *Settings) { s.Alarms[0].Name = "Drei" })
	if b, _ := os.ReadFile(p + ".prev"); !strings.Contains(string(b), "Drei") {
		t.Fatal("Kopie nach 10 Minuten nicht nachgezogen")
	}
}

// Umbenennung (Dezember 2026): fehlen die Einstellungen unter dem neuen Namen, übernimmt afterpartyd die von
// leuchtfeuerd (samt Sicherung); vorhandene neue bleiben unberührt
func TestAdoptLegacySettings(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "afterpartyd.json")
	os.WriteFile(filepath.Join(d, "leuchtfeuerd.json"), []byte(`{"a":1}`), 0o600)
	os.WriteFile(filepath.Join(d, "leuchtfeuerd.json.prev"), []byte(`{"a":0}`), 0o600)
	adoptLegacySettings(p)
	if b, _ := os.ReadFile(p); string(b) != `{"a":1}` {
		t.Fatalf("nicht übernommen: %q", b)
	}
	if b, _ := os.ReadFile(p + ".prev"); string(b) != `{"a":0}` {
		t.Fatalf("Sicherung nicht übernommen: %q", b)
	}
	os.WriteFile(filepath.Join(d, "leuchtfeuerd.json"), []byte(`{"a":2}`), 0o600)
	adoptLegacySettings(p)
	if b, _ := os.ReadFile(p); string(b) != `{"a":1}` {
		t.Fatalf("neue überschrieben: %q", b)
	}
}

// Eine Einstellungsdatei der Version 1.0.4 (testdata, Form wie auf einem Lautsprecher) lädt nach dem Aufräumen:
// Bausteine der entfernten Arten (Unwetterwarnungen, Pollenflug) fallen still weg, ebenso Feiertage und MQTT samt
// Passwort; die alte Anbindung (eigene Integration und Wyoming) wird ESPHome, das Aktivierungswort in Home Assistant
// (nur Wyoming) eines auf dem Lautsprecher. Alles andere bleibt, auch gespeicherte Podcast-Adressen, die erlaubte
// Adresse und das Token von Home Assistant. Beim nächsten Speichern ist nichts davon mehr in der Datei.
func TestSettingsFrom104Cleaned(t *testing.T) {
	b, err := os.ReadFile("testdata/settings-1.0.4.json")
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "afterpartyd.json")
	os.WriteFile(p, b, 0o600)
	st := loadStore(p)
	s := st.Snapshot()
	check104Briefing(t, s)
	if len(s.Alarms) != 1 || s.Alarms[0].Time != "06:45" || s.Timezone != "America/Chicago" || len(s.Radio) != 3 {
		t.Fatalf("Einstellungen verloren: %+v %s %d", s.Alarms, s.Timezone, len(s.Radio))
	}
	check104Link(t, st)
	if err := st.Update(func(*Settings) {}); err != nil {
		t.Fatal(err)
	}
	saved, _ := os.ReadFile(p)
	for _, gone := range []string{`"warnings"`, `"pollen"`, `"region"`, `"holidays"`, `"skipHolidays"`, `"mqtt"`, "example-password", `"legacy"`, `"wake"`, `"port":10700`} {
		if strings.Contains(string(saved), gone) {
			t.Errorf("%s noch gespeichert", gone)
		}
	}
}

// check104Briefing: Bausteine nach dem Laden der Datei 1.0.4; die Briefing-Prüfung nimmt sie an (die Oberfläche
// schickt sie so zurück).
func check104Briefing(t *testing.T, s Settings) {
	t.Helper()
	var types []string
	for _, it := range s.Briefing.Items {
		types = append(types, it.Type)
	}
	if got := strings.Join(types, " "); got != "greeting weather calendar calendar podcast text" {
		t.Fatalf("Bausteine: %s", got)
	}
	if it := s.Briefing.Items[4]; !it.On || !strings.Contains(it.URL, "podcast-ts100") {
		t.Fatalf("gespeicherter Podcast verändert: %+v", it)
	}
	if err := s.Briefing.check(); err != nil {
		t.Fatalf("Briefing nach dem Laden abgelehnt: %v", err)
	}
}

// check104Link: die alte Anbindung ist ESPHome, Zuhören auf dem Lautsprecher; Adresse, Token und der Stand vor dem
// Umzug (für migrateAPIKeys) bleiben.
func check104Link(t *testing.T, st *store) {
	t.Helper()
	s := st.Snapshot()
	if s.HA.Link != "esphome" || s.Voice.Mode != "local" || s.Voice.Allow != "192.168.1.10" || s.HA.Token != "example-token" ||
		!s.Voice.Enabled || s.Schema != settingsSchema {
		t.Fatalf("Anbindung: %+v %+v", s.HA, s.Voice)
	}
	if st.fromSchema != 0 || st.fromLink != "legacy" {
		t.Fatalf("Stand vor dem Umzug: %d %q", st.fromSchema, st.fromLink)
	}
}
