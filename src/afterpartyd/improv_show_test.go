package main

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

// Over the real bus: the setup reports itself, the ring twinkles, and the buttons keep their normal job.
func TestImprovShowsSetup(t *testing.T) {
	ta := newTestApp(t, "2026-10-05 07:00:00")
	ta.st.Update(func(s *Settings) { s.Buttons = map[string]map[string]string{"play": {"short": "mute_toggle"}} })
	sock := filepath.Join(t.TempDir(), "bus.sock")
	go ta.bus.Serve(sock)
	var fr ringFrame
	if ta.setupScene(time.Now(), &fr) {
		t.Fatal("the ring twinkles without a setup")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go showSetup(ctx, sock)
	if !waitFor(func() bool { return ta.setup.running(time.Now()) }) {
		t.Fatal("setup not reported")
	}
	if !ta.setupScene(time.Now(), &fr) || fr == (ringFrame{}) {
		t.Fatal("the ring is dark")
	}
	ta.onButton("play", "short")
	if _, muted, _ := ta.vol.Get(); !muted {
		t.Fatal("the button does nothing during setup")
	}
	if ta.setup.running(time.Now().Add(5 * time.Second)) {
		t.Fatal("the ring twinkles on after the setup ended")
	}
}
