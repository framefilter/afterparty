package main

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

// Über den echten Bus: Die Einrichtung meldet sich, der Ring funkelt, und ein Tastendruck gibt sie frei, ohne seine
// normale Aufgabe zu erledigen (die Vorgabe schaltet stumm). Drehrad und Reset-Taste geben nichts frei.
func TestImprovButtonAllowsSetup(t *testing.T) {
	ta := newTestApp(t, "2026-10-05 07:00:00")
	ta.st.Update(func(s *Settings) {
		s.Buttons = map[string]map[string]string{"play": {"short": "mute_toggle"}, "mic": {"short": "mute_toggle"}}
	})
	sock := filepath.Join(t.TempDir(), "bus.sock")
	go ta.bus.Serve(sock)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	muted := func() bool { _, m, _ := ta.vol.Get(); return m }
	var fr ringFrame
	if ta.setupScene(time.Now(), &fr) {
		t.Fatal("Ring funkelt ohne Einrichtung")
	}
	auth := &improvAuth{}
	go auth.listenButtons(ctx, sock, 10*time.Millisecond)
	ctxShow, stopShow := context.WithCancel(ctx)
	go showSetup(ctxShow, sock, func() bool { return !auth.ok() })
	if !waitFor(func() bool { _, w := ta.setup.get(time.Now()); return w && ta.bus.listeners() == 1 }) {
		t.Fatal("Einrichtung nicht gemeldet")
	}
	if !ta.setupScene(time.Now(), &fr) || fr == (ringFrame{}) {
		t.Fatal("Ring dunkel")
	}
	for _, name := range []string{"volumeup", "reset-short"} {
		ta.onButton(name, "short")
	}
	time.Sleep(50 * time.Millisecond)
	if auth.ok() {
		t.Fatal("Drehrad oder Reset-Taste geben frei")
	}
	ta.onButton("play", "short")
	if !waitFor(auth.ok) || muted() {
		t.Fatalf("freigegeben %v, stumm %v", auth.ok(), muted())
	}
	// freigegeben und nachher: die Tasten tun wieder das Übliche
	if !waitFor(func() bool { _, w := ta.setup.get(time.Now()); return !w }) {
		t.Fatal("wartet weiter")
	}
	stopShow()
	if ta.onButton("mic", "short"); !muted() {
		t.Fatal("Taste ohne Wirkung")
	}
	if run, _ := ta.setup.get(time.Now().Add(5 * time.Second)); run {
		t.Fatal("Ring funkelt weiter, obwohl die Einrichtung endete")
	}
}

func TestImprovAuthorizationExpires(t *testing.T) {
	a := &improvAuth{}
	s := newGATT("x", nil, nil, a, t.Logf)
	a.press()
	s.refresh()
	a.until = time.Now().Add(-time.Second)
	if !s.refresh() || s.a[s.hs["state"]-1].val[0] != improvAwaiting {
		t.Fatal("Freigabe läuft nicht ab")
	}
}
