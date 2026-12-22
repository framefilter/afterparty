package main

import (
	"testing"
)

// startApp: wie main beim Start (Wecker-Zustand lesen und anlegen)
func startApp(t *testing.T, at string) *testApp {
	ta := newTestApp(t, "2026-10-01 "+at)
	ta.sch.restoreAlarms()
	return ta
}

// restartAt: afterpartyd neu gestartet um <hh:mm:ss> am 2026-10-01: neues Programm, dieselben Dateien, Wiederaufnahme
// wie in main (restoreAlarms), dann ein Takt.
func restartAt(t *testing.T, ta *testApp, at string) *testApp {
	r := restartApp(t, ta.st.path, ta.now)
	r.at("2026-10-01 " + at)
	r.sch.restoreAlarms()
	r.sch.tick()
	return r
}

// Ein Wecker, dessen Minute ganz in einen Neustart fiel, klingelt nach, aber nur bis 10 Minuten zu spät.
func TestAlarmMissedDuringRestart(t *testing.T) {
	for at, want := range map[string]int{"06:33:00": 1, "06:39:59": 1, "06:41:00": 0} {
		ta := startApp(t, "06:29:30")
		addAlarm(ta, Alarm{ID: "a", Name: "Arbeit", Time: "06:30", Enabled: true, Source: "tone"})
		ta.sch.tick()
		r := restartAt(t, ta, at)
		if r.pl.plays != want {
			t.Errorf("zurück um %s: %d mal geklingelt, erwartet %d", at, r.pl.plays, want)
		}
		r.at("2026-10-01 06:42:00")
		r.sch.tick()
		if r.pl.plays != want {
			t.Errorf("zurück um %s: später noch einmal geklingelt", at)
		}
	}
}

// Schlummern übersteht einen Neustart; ist das Schlummer-Ende verpasst, klingelt er bis 10 Minuten zu spät.
func TestAlarmSnoozeSurvivesRestart(t *testing.T) {
	for at, want := range map[string]int{"06:33:30": 1, "06:45:00": 1, "06:52:00": 0} {
		ta := startApp(t, "06:30:00")
		addAlarm(ta, Alarm{ID: "a", Name: "Arbeit", Time: "06:30", Enabled: true, Source: "tone", Snooze: 9})
		ta.sch.tick()
		ta.at("2026-10-01 06:31:00")
		ta.sch.Snooze() // bis 06:40
		r := restartAt(t, ta, at)
		r.at("2026-10-01 06:40:01")
		if at > "06:40:01" {
			r.at("2026-10-01 " + at)
		}
		r.sch.tick()
		if r.pl.plays != want || (want == 1 && r.sch.State().State != "ringing") {
			t.Errorf("Neustart %s: %d mal geklingelt (%s), erwartet %d", at, r.pl.plays, r.sch.State().State, want)
		}
	}
}

// Ein klingelnder Wecker klingelt nach einem Neustart weiter.
func TestAlarmRingingSurvivesRestart(t *testing.T) {
	ta := startApp(t, "06:30:00")
	addAlarm(ta, Alarm{ID: "a", Name: "Arbeit", Time: "06:30", Enabled: true, Source: "tone", MaxMins: 30})
	ta.sch.tick()
	r := restartAt(t, ta, "06:32:10")
	if r.pl.kind != "alarm" || r.sch.State().State != "ringing" {
		t.Fatalf("klingelnder Wecker nach dem Neustart: %q %q", r.pl.kind, r.sch.State().State)
	}
	// Höchstdauer zählt ab dem ersten Klingeln, nicht ab dem Neustart
	r.at("2026-10-01 07:00:30")
	r.sch.tick()
	if r.sch.State().Active {
		t.Fatal("Höchstdauer ab dem Neustart gezählt")
	}
}

// Ein gestoppter Wecker klingelt nach einem Neustart in derselben Minute nicht noch einmal.
func TestStoppedAlarmNotReRungAfterRestart(t *testing.T) {
	ta := startApp(t, "06:30:05")
	addAlarm(ta, Alarm{ID: "a", Name: "Arbeit", Time: "06:30", Enabled: true, Source: "tone"})
	ta.sch.tick()
	ta.at("2026-10-01 06:30:20")
	ta.sch.StopAlarm()
	r := restartAt(t, ta, "06:30:40")
	if r.pl.plays != 0 || r.sch.State().Active {
		t.Fatalf("gestoppter Wecker klingelt wieder (%d, %s)", r.pl.plays, r.sch.State().State)
	}
}
