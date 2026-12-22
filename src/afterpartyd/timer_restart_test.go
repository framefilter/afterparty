package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// restartApp: Neustart von afterpartyd nachgebildet, ein neues Programm liest dieselbe Einstellungsdatei.
func restartApp(t *testing.T, path string, now time.Time) *testApp {
	ta := newTestApp(t, "2026-10-01 00:00:00")
	ta.app.st = loadStore(path)
	ta.app.sch = newScheduler(ta.app)
	ta.app.sch.tickFile = filepath.Join(filepath.Dir(path), "alarm.tick")
	ta.sch, ta.st, ta.now = ta.app.sch, ta.app.st, now
	return ta
}

// Ein Timer, der während eines Neustarts abläuft, klingelt danach (bis 15 Minuten zu spät); ältere werden gemeldet,
// nicht geläutet (sonst klingelte nachts ein vergessener Küchentimer).
func TestTimerEndedDuringRestart(t *testing.T) {
	ta := newTestApp(t, "2026-10-01 12:00:00")
	base := ta.now
	ta.sch.AddTimer("Ofen", 600)    // endet 12:10
	ta.sch.AddTimer("Wäsche", 3600) // endet 13:00
	ta.sch.AddTimer("Tee", 7200)    // endet 14:00
	path := ta.st.path

	r := restartApp(t, path, base.Add(10*time.Minute+10*time.Second))
	r.sch.restartTimers()
	r.sch.tick()
	if r.pl.kind != "timer" || r.pl.name != "Ofen" {
		t.Fatalf("10 s zu spät: klingelt nicht (%q %q)", r.pl.kind, r.pl.name)
	}
	if n := len(r.st.Snapshot().Timers); n != 2 {
		t.Fatalf("nach dem Klingeln %d Timer statt 2", n)
	}

	r2 := restartApp(t, path, base.Add(80*time.Minute)) // Wäsche 20 min vorbei, Tee läuft noch
	var ev []string
	r2.Listen(func(k string, d map[string]any) { ev = append(ev, fmt.Sprint(k, " ", d["state"], " ", d["name"])) })
	r2.sch.restartTimers()
	r2.sch.tick()
	if r2.pl.plays != 0 {
		t.Fatalf("20 min zu spät geläutet: %q", r2.pl.name)
	}
	tm := r2.st.Snapshot().Timers
	if len(tm) != 1 || tm[0].Name != "Tee" {
		t.Fatalf("verpasster Timer nicht entfernt oder laufender verloren: %+v", tm)
	}
	if !strings.Contains(strings.Join(ev, "|"), "timer missed Wäsche") {
		t.Fatalf("verpasster Timer nicht gemeldet: %v", ev)
	}
}

// Ein Timer, der endet, während ein Wecker klingelt, bringt den Wecker nie zum Schweigen: er wartet, bis der Wecker
// gestoppt oder schlummernd ist, und klingelt dann (Ton- und Stream-Wecker).
func TestTimerNeverSilencesAlarm(t *testing.T) {
	for _, src := range []string{"tone", "url:http://example.invalid/s.mp3"} {
		ta := newTestApp(t, "2026-10-01 06:29:40")
		addAlarm(ta, Alarm{ID: "a", Name: "Arbeit", Time: "06:30", Enabled: true, Source: src, MaxMins: 30})
		ta.sch.AddTimer("Eier", 30) // endet 06:30:10
		ta.at("2026-10-01 06:30:00")
		ta.sch.tick()
		ta.pl.state = "playing"
		for _, at := range []string{"06:30:10", "06:30:11", "06:31:30"} {
			ta.at("2026-10-01 " + at)
			ta.sch.tick()
			if k, _, _, _ := ta.pl.Info(); k != "alarm" {
				t.Fatalf("%s %s: Wecker verdrängt (Spieler %q)", src, at, k)
			}
		}
		if n := len(ta.st.Snapshot().Timers); n != 1 {
			t.Fatalf("%s: Timer weg, bevor er klingeln konnte (%d)", src, n)
		}
		ta.sch.stopAlarmNow()
		ta.at("2026-10-01 06:31:31")
		ta.sch.tick()
		if k, n, _, _ := ta.pl.Info(); k != "timer" || n != "Eier" {
			t.Fatalf("%s: Timer klingelt nach dem Wecker nicht (%q %q)", src, k, n)
		}
	}
}
