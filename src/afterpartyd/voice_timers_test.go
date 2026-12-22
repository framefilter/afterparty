package main

import (
	"net"
	"testing"
	"time"
)

// Timer per Sprache: Home Assistant meldet sie dem Satelliten (timer-started/-updated/-cancelled), klingeln muss der
// Lautsprecher selbst. Sie werden zu eigenen Timern (Oberfläche, Home Assistant, Klingeln); Timer mit einem Befehl
// ("in 5 Minuten Licht aus") klingeln nicht.
func TestVoiceTimers(t *testing.T) {
	ta := newTestApp(t, "2026-10-05 07:00:00")
	v := newVoice(ta.app)
	timers := func() []Timer { return ta.st.Snapshot().Timers }

	v.timerEvent("timer-started", map[string]any{"id": "h1", "total_seconds": 300.0, "name": "Pasta"})
	if ts := timers(); len(ts) != 1 || ts[0].Name != "Pasta" || ts[0].Total != 300 || ts[0].Voice != "h1" {
		t.Fatalf("gestartet: %+v", ts)
	}
	v.timerEvent("timer-started", map[string]any{"id": "h2", "total_seconds": 60.0, "command": map[string]any{"text": "turn off the lights"}})
	if len(timers()) != 1 {
		t.Fatalf("Timer mit Befehl darf nicht klingeln: %+v", timers())
	}
	v.timerEvent("timer-updated", map[string]any{"id": "h1", "is_active": false, "total_seconds": 250.0})
	if len(timers()) != 0 {
		t.Fatalf("angehalten: %+v", timers())
	}
	v.timerEvent("timer-updated", map[string]any{"id": "h1", "is_active": true, "total_seconds": 250.0})
	if ts := timers(); len(ts) != 1 || ts[0].Name != "Pasta" || ts[0].Total != 250 || ts[0].Voice != "h1" {
		t.Fatalf("weiter: %+v", ts)
	}
	v.timerEvent("timer-updated", map[string]any{"id": "h1", "is_active": true, "total_seconds": 120.0})
	if ts := timers(); len(ts) != 1 || ts[0].Total != 120 {
		t.Fatalf("geändert: %+v", ts)
	}
	v.timerEvent("timer-cancelled", map[string]any{"id": "h1"})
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

// Home Assistant verbindet sich nach einem Abbruch neu, bevor die alte Verbindung abgelaufen ist: dieselbe Adresse
// übernimmt, die alte Verbindung wird geschlossen.
func TestVoiceSameHostReconnect(t *testing.T) {
	ta := newTestApp(t, "2026-10-05 07:00:00")
	v, addr, _ := voiceListen(t, ta, "127.0.0.1")
	c1, _ := net.Dial("tcp", addr)
	defer c1.Close()
	writeWyoming(c1, "run-satellite", nil, nil)
	time.Sleep(100 * time.Millisecond)
	c2, _ := net.Dial("tcp", addr)
	defer c2.Close()
	writeWyoming(c2, "run-satellite", nil, nil)
	time.Sleep(100 * time.Millisecond)
	v.mu.Lock()
	ok := v.active != nil && v.active.String() == c2.LocalAddr().String()
	v.mu.Unlock()
	if !ok || !closed(c1) {
		t.Fatal("Neuverbindung derselben Adresse nicht übernommen")
	}
}
