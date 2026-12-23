package main

import "testing"

// Timer per Sprache: Home Assistant meldet sie dem Satelliten (timer-started/-updated/-cancelled), klingeln muss der
// Lautsprecher selbst. Sie werden zu eigenen Timern (Oberfläche, Home Assistant, Klingeln); angehaltene verschwinden,
// bis sie weiterlaufen.
func TestVoiceTimers(t *testing.T) {
	ta := newTestApp(t, "2026-10-05 07:00:00")
	v := newVoice(ta.app)
	timers := func() []Timer { return ta.st.Snapshot().Timers }

	v.timerEvent("timer-started", haTimer{ID: "h1", Secs: 300, Name: "Pasta", Active: true})
	if ts := timers(); len(ts) != 1 || ts[0].Name != "Pasta" || ts[0].Total != 300 || ts[0].Voice != "h1" {
		t.Fatalf("gestartet: %+v", ts)
	}
	v.timerEvent("timer-updated", haTimer{ID: "h1", Active: false, Secs: 250})
	if len(timers()) != 0 {
		t.Fatalf("angehalten: %+v", timers())
	}
	v.timerEvent("timer-updated", haTimer{ID: "h1", Active: true, Secs: 250})
	if ts := timers(); len(ts) != 1 || ts[0].Name != "Pasta" || ts[0].Total != 250 || ts[0].Voice != "h1" {
		t.Fatalf("weiter: %+v", ts)
	}
	v.timerEvent("timer-updated", haTimer{ID: "h1", Active: true, Secs: 120})
	if ts := timers(); len(ts) != 1 || ts[0].Total != 120 {
		t.Fatalf("geändert: %+v", ts)
	}
	v.timerEvent("timer-cancelled", haTimer{ID: "h1"})
	if len(timers()) != 0 {
		t.Fatalf("abgebrochen: %+v", timers())
	}
}

// Das Mikrofon wird gezielt an- oder ausgeschaltet (Home Assistant), nicht umgeschaltet.
func TestVoiceSetMuted(t *testing.T) {
	ta := newTestApp(t, "2026-10-05 07:00:00")
	v := newVoice(ta.app)
	for _, m := range []bool{true, true, false, false, true} {
		if err := v.SetMuted(m); err != nil || ta.st.Snapshot().Voice.Muted != m {
			t.Fatalf("SetMuted(%v): %v, gespeichert %v", m, err, ta.st.Snapshot().Voice.Muted)
		}
	}
}
