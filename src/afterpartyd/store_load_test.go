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
