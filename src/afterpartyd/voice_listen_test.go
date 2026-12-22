package main

import (
	"errors"
	"testing"
)

// instantLink: Home Assistant antwortet schon, während die Anfrage noch rausgeht (die Ereignisse kommen auf einer
// anderen Goroutine; hier gleich im Aufruf, damit es nicht vom Zufall abhängt).
type instantLink struct {
	countLink
	during func()
	err    error
}

func (l *instantLink) startRun(string) error {
	if l.during != nil {
		l.during()
	}
	return l.err
}

// Erkannter Text, bevor listen() zurückkommt: der Zustand bleibt "thinking" (vorher setzte listen() danach
// "listening" und überschrieb ihn, unter Last sichtbar in TestESPHomeAnnounceWaitsForReply).
func TestListenStateBeforeTheRequest(t *testing.T) {
	ta := newTestApp(t, "2026-10-05 07:00:00")
	v := newVoice(ta.app)
	v.state = "idle"
	l := &instantLink{}
	l.during = func() {
		if st := state(v); st != "listening" {
			t.Errorf("während der Anfrage: %q, erwartet listening", st)
		}
		v.setState("thinking")
	}
	if err := v.listen(l, ""); err != nil {
		t.Fatal(err)
	}
	if st := state(v); st != "thinking" {
		t.Fatalf("danach: %q, erwartet thinking", st)
	}
	l = &instantLink{err: errors.New("weg")}
	v.state = "idle"
	if err := v.listen(l, ""); err == nil {
		t.Fatal("Fehler verschluckt")
	}
	if st := state(v); st != "idle" {
		t.Fatalf("nach gescheiterter Anfrage: %q, erwartet idle", st)
	}
}

func state(v *voiceSat) string {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.state
}
