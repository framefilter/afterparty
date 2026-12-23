package main

import (
	"bytes"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func addAlarm(ta *testApp, a Alarm) {
	ta.st.Update(func(s *Settings) { s.Alarms = append(s.Alarms, a) })
}

// 2026-10-01 ist ein Donnerstag.
func TestAlarmRingsOnceAtItsMinute(t *testing.T) {
	ta := newTestApp(t, "2026-10-01 07:29:58")
	addAlarm(ta, Alarm{ID: "a", Name: "Arbeit", Time: "07:30", Days: []int{1, 2, 3, 4, 5}, Enabled: true, Source: "tone"})
	ta.sch.tick()
	if ta.pl.plays != 0 {
		t.Fatal("klingelt zu früh")
	}
	ta.at("2026-10-01 07:30:00")
	ta.sch.tick()
	ta.at("2026-10-01 07:30:30")
	ta.sch.tick()
	if ta.pl.plays != 1 || ta.pl.kind != "alarm" {
		t.Fatalf("erwartet ein Klingeln, plays=%d kind=%q", ta.pl.plays, ta.pl.kind)
	}
	if st := ta.sch.State(); st.State != "ringing" {
		t.Fatalf("Zustand %v", st)
	}
	if ta.src.Active() != "alarm" {
		t.Fatalf("aktive Quelle %q", ta.src.Active())
	}
	ta.sch.StopAlarm()
	if ta.sch.State().State != "idle" || ta.src.Active() != "" {
		t.Fatal("nicht gestoppt")
	}
}

func TestAlarmNotOnWeekendOrSkippedDay(t *testing.T) {
	ta := newTestApp(t, "2026-10-03 07:30:00") // Samstag
	addAlarm(ta, Alarm{ID: "a", Time: "07:30", Days: []int{1, 2, 3, 4, 5}, Enabled: true})
	ta.sch.tick()
	if ta.pl.plays != 0 {
		t.Fatal("klingelt am Samstag")
	}
	next, _ := ta.sch.NextAlarm()
	if want := "2026-10-05 07:30"; next.Format("2006-01-02 15:04") != want {
		t.Fatalf("nächster Wecker %v, erwartet %s", next, want)
	}
	day, err := ta.sch.SkipNext("a", true)
	if err != nil || day != "2026-10-05" {
		t.Fatalf("aussetzen: %q %v", day, err)
	}
	next, _ = ta.sch.NextAlarm()
	if next.Format("2006-01-02") != "2026-10-06" {
		t.Fatalf("nach Aussetzen: %v", next)
	}
	ta.at("2026-10-05 07:30:00")
	ta.sch.tick()
	if ta.pl.plays != 0 {
		t.Fatal("klingelt trotz Aussetzen")
	}
	// am Tag danach wird das Aussetzen vergessen
	ta.at("2026-10-06 06:00:00")
	ta.sch.tick()
	if ta.st.Snapshot().Alarms[0].SkipDate != "" {
		t.Fatal("SkipDate nicht gelöscht")
	}
}

// Die Feiertage (nur deutsche Regeln) sind entfernt: ein Wecker aus einer älteren Datei, der an Feiertagen aussetzen
// sollte, klingelt jetzt auch an ihnen; die alten Felder werden beim Laden ignoriert.
func TestAlarmOldSkipHolidaysRings(t *testing.T) {
	ta := newTestApp(t, "2026-10-03 06:00:00") // ein Feiertag in der alten Region
	p := filepath.Join(t.TempDir(), "afterpartyd.json")
	os.WriteFile(p, []byte(`{"setupDone":true,"holidays":"DE-HH","alarms":[{"id":"a","time":"08:00","days":[],"enabled":true,"skipHolidays":true}]}`), 0o600)
	ta.st.S = loadStore(p).Snapshot()
	next, _ := ta.sch.NextAlarm()
	if next.Format("2006-01-02") != "2026-10-03" {
		t.Fatalf("nächster Wecker %v, erwartet heute", next)
	}
	b, _ := json.Marshal(ta.st.Snapshot())
	if strings.Contains(string(b), "olidays") {
		t.Fatalf("Feiertagsfelder gespeichert: %s", b)
	}
}

func TestAlarmRadioAndURLSource(t *testing.T) {
	ta := newTestApp(t, "2026-10-01 07:30:00")
	ta.st.Update(func(s *Settings) { s.Radio = []Preset{{Name: "A", URL: "http://a"}} })
	addAlarm(ta, Alarm{ID: "a", Time: "07:30", Enabled: true, Source: "radio:0"})
	addAlarm(ta, Alarm{ID: "b", Time: "07:31", Enabled: true, Source: "url:https://server/datei.mp3"})
	ta.sch.tick()
	if ta.pl.url != "http://a" {
		t.Fatalf("Radio: %q", ta.pl.url)
	}
	ta.at("2026-10-01 07:31:00")
	ta.sch.tick()
	if ta.pl.url != "https://server/datei.mp3" {
		t.Fatalf("URL: %q", ta.pl.url)
	}
}

func TestSnoozeOverMidnight(t *testing.T) {
	ta := newTestApp(t, "2026-10-01 23:55:00")
	addAlarm(ta, Alarm{ID: "a", Time: "23:55", Enabled: true, Snooze: 9})
	ta.sch.tick()
	if !ta.sch.Snooze() {
		t.Fatal("Schlummern geht nicht")
	}
	ta.at("2026-10-02 00:03:00")
	ta.sch.tick()
	if ta.pl.plays != 1 {
		t.Fatal("zu früh wieder geklingelt")
	}
	ta.at("2026-10-02 00:04:01")
	ta.sch.tick()
	if ta.pl.plays != 2 || ta.sch.State().State != "ringing" {
		t.Fatalf("nach dem Schlummern nicht wieder geklingelt (plays=%d)", ta.pl.plays)
	}
}

func TestDaylightSavingEnd(t *testing.T) {
	// 2026-10-25: die Uhr springt um 03:00 auf 02:00 zurück; ein Wecker um 02:30 darf nur einmal klingeln.
	ta := newTestApp(t, "2026-10-25 02:30:00")
	addAlarm(ta, Alarm{ID: "a", Time: "02:30", Enabled: true})
	ta.sch.tick()
	ta.sch.StopAlarm()
	ta.now = ta.now.Add(time.Hour) // zweites 02:30 (Winterzeit)
	if ta.now.Format("15:04") != "02:30" {
		t.Skipf("Zeitzonendaten ohne Umstellung: %v", ta.now)
	}
	ta.sch.tick()
	if ta.pl.plays != 1 {
		t.Fatalf("klingelt bei der Zeitumstellung %d-mal", ta.pl.plays)
	}
}

func TestTimerFiresAndIsRemoved(t *testing.T) {
	ta := newTestApp(t, "2026-10-01 12:00:00")
	ta.sch.AddTimer("Tee", 180)
	ta.at("2026-10-01 12:02:59")
	ta.sch.tick()
	if ta.pl.plays != 0 {
		t.Fatal("Timer zu früh")
	}
	ta.at("2026-10-01 12:03:00")
	ta.sch.tick()
	if ta.pl.kind != "timer" || len(ta.st.Snapshot().Timers) != 0 {
		t.Fatalf("Timer: kind=%q übrig=%d", ta.pl.kind, len(ta.st.Snapshot().Timers))
	}
}

func TestTimerSaveErrorLogged(t *testing.T) {
	ta := newTestApp(t, "2026-10-01 12:00:00")
	ta.sch.AddTimer("Tee", 180)
	ta.st.path = filepath.Join(t.TempDir(), "fehlt", "afterpartyd.json")

	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)

	ta.at("2026-10-01 12:03:00")
	ta.sch.tick()
	if !strings.Contains(buf.String(), "Saving timer") {
		t.Fatalf("Speicherfehler nicht protokolliert: %q", buf.String())
	}
}

func TestSunriseProgress(t *testing.T) {
	ta := newTestApp(t, "2026-10-01 06:59:00")
	addAlarm(ta, Alarm{ID: "a", Time: "07:30", Enabled: true, Sunrise: 20})
	if _, ok := ta.sch.SunriseProgress(); ok {
		t.Fatal("Lichtwecker zu früh")
	}
	ta.at("2026-10-01 07:20:00")
	p, ok := ta.sch.SunriseProgress()
	if !ok || p < 0.49 || p > 0.51 {
		t.Fatalf("Fortschritt %v %v", p, ok)
	}
	c0, c1 := sunriseColor(0.1), sunriseColor(0.9)
	if int(c1[0])+int(c1[1])+int(c1[2]) <= int(c0[0])+int(c0[1])+int(c0[2]) {
		t.Fatal("Lichtwecker wird nicht heller")
	}
}

func TestSleepTimerFadesAndStops(t *testing.T) {
	ta := newTestApp(t, "2026-10-01 22:00:00")
	ta.pl.PlayURL("radio", "A", "http://a")
	ta.src.Update("radio", "playing", nil)
	ta.sch.SetSleep(30)
	if r := ta.sch.SleepRemaining(); r != 1800 {
		t.Fatalf("Restzeit %d", r)
	}
	ta.at("2026-10-01 22:30:00")
	ta.sch.mu.Lock()
	ta.sch.sleepBusy = true
	ta.sch.mu.Unlock()
	// sleepNow ohne 30 s Ausblenden prüfen: Lautstärke 0 überspringt die Stufen
	ta.vol.SetVolume(0)
	ta.sch.sleepNow()
	if k, _, _, _ := ta.pl.Info(); k != "" {
		t.Fatal("Radio läuft noch")
	}
	if ta.sch.SleepRemaining() != 0 {
		t.Fatal("Schlummertimer nicht beendet")
	}
}

// REL-16: am Tag der Umstellung auf Sommerzeit gibt es 02:00 bis 02:59 nicht (Europe/Berlin, 28.03.2027: 02:00 ->
// 03:00). Ein Wecker zu so einer Zeit klingelt in der ersten Minute danach (03:00), einmal; am nächsten Tag wieder
// zu seiner Zeit.
func TestAlarmInSkippedHourRingsAfterIt(t *testing.T) {
	for _, hm := range []string{"02:00", "02:30", "02:59"} {
		ta := newTestApp(t, "2027-03-28 01:59:30")
		addAlarm(ta, Alarm{ID: "a", Name: "Früh", Time: hm, Enabled: true, Source: "tone"})
		if next, _ := ta.sch.NextAlarm(); next.Format("2006-01-02 15:04") != "2027-03-28 03:00" {
			t.Fatalf("%s: nächster Wecker %v", hm, next)
		}
		ta.sch.tick()
		if ta.pl.plays != 0 {
			t.Fatalf("%s: zu früh geklingelt", hm)
		}
		ta.at("2027-03-28 03:00:05")
		ta.sch.tick()
		if ta.pl.plays != 1 {
			t.Fatalf("%s: um 03:00 nicht geklingelt (%d)", hm, ta.pl.plays)
		}
		ta.sch.StopAlarm()
		ta.at("2027-03-28 03:00:40")
		ta.sch.tick()
		ta.at("2027-03-28 03:30:00")
		ta.sch.tick()
		if ta.pl.plays != 1 {
			t.Fatalf("%s: noch einmal geklingelt (%d)", hm, ta.pl.plays)
		}
		ta.at("2027-03-29 " + hm + ":00")
		ta.sch.tick()
		if ta.pl.plays != 2 {
			t.Fatalf("%s: am nächsten Tag nicht zu seiner Zeit (%d)", hm, ta.pl.plays)
		}
	}
}
