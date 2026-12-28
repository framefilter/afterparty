package main

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func soundsIn(t *testing.T) {
	old := dataDir
	dataDir = t.TempDir()
	t.Cleanup(func() { dataDir = old })
}

// The sound after the wake word: built in, the owner's own (short), or none.
func TestWakeSound(t *testing.T) {
	soundsIn(t)
	builtIn := wakeSound(false)
	if len(builtIn) == 0 || wakeSound(true) != nil {
		t.Fatalf("built in %d bytes, off %d bytes", len(builtIn), len(wakeSound(true)))
	}
	if replaceTone("wake", sineWAV(22050, 1, 16, 3, 500)) == nil {
		t.Fatal("3 seconds accepted: the speaker is already listening then")
	}
	if err := replaceTone("wake", sineWAV(22050, 1, 16, 1, 500)); err != nil {
		t.Fatal(err)
	}
	own := wakeSound(false)
	if n := 48000 * 4; len(own) < n-400 || len(own) > n+400 || bytes.Equal(own, builtIn) {
		t.Fatalf("own sound: %d bytes, want about 1 s of 48 kHz stereo", len(own))
	}
	if wakeSound(true) != nil {
		t.Fatal("off does not count for the own sound")
	}
	if err := resetTone("wake"); err != nil || !bytes.Equal(wakeSound(false), builtIn) {
		t.Fatalf("back to the built-in one: %v", err)
	}
}

// The list knows when a stock file is played, also through a link, and does not call the built-in chime the owner's own.
func TestSoundRoles(t *testing.T) {
	soundsIn(t)
	sys := t.TempDir()
	os.MkdirAll(filepath.Join(sys, "cortana"), 0o755)
	os.Symlink("cortana", filepath.Join(sys, "podium"))
	for _, n := range []string{"start.wav", "pair.wav", "listening.wav"} {
		os.WriteFile(filepath.Join(sys, "cortana", n), sineWAV(16000, 1, 16, 0.5, 660), 0o644)
	}
	oldHW, oldRoots := hw, soundRoots
	tg := targets["invoke"]
	tg.Cues = map[string]string{"bt_pairing": filepath.Join(sys, "podium", "pair.wav")}
	start := filepath.Join(sys, "cortana", "start.wav")
	tg.StartSound = &startSoundSpec{Path: start}
	hw, soundRoots = tg, []string{sys}
	t.Cleanup(func() { hw, soundRoots = oldHW, oldRoots })
	s := newSoundStore()
	roles := func() map[string]vendorSound {
		m := map[string]vendorSound{}
		for _, v := range s.Scan(true) {
			m[v.Name] = v
		}
		return m
	}
	m := roles()
	if m["start.wav"].Role != "start" || m["pair.wav"].Role != "bt_pairing" || m["listening.wav"].Role != "" {
		t.Fatalf("%+v", m)
	}
	s.writeMap(map[string]string{start: "start-chime.wav"})
	if roles()["start.wav"].Replaced {
		t.Error("the built-in chime shown as the owner's own")
	}
	s.writeMap(map[string]string{start: vendorFile(start)})
	if !roles()["start.wav"].Replaced {
		t.Error("the owner's own start sound not shown")
	}
}

// The switch reaches the speaker: the route saves it and tells everyone, and then no player starts.
func TestWakeSoundSwitch(t *testing.T) {
	soundsIn(t)
	ta := newTestApp(t, "2026-10-05 07:00:00")
	ta.sounds = newSoundStore()
	ta.sysFn = func() sysStatus { return sysStatus{} }
	oldWrap := wrapAuth
	wrapAuth = func(_ *webServer, h http.Handler) http.Handler { return h }
	t.Cleanup(func() { wrapAuth = oldWrap })
	srv := httptest.NewServer((&webServer{app: ta.app}).routes())
	defer srv.Close()
	bin := t.TempDir()
	log := filepath.Join(bin, "played")
	os.WriteFile(filepath.Join(bin, "aplay"), []byte("#!/bin/sh\ncat > "+log+"\n"), 0o755)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	v := &voiceSat{a: ta.app, aplay: func(int, int, int) *exec.Cmd { return exec.Command("aplay") }}
	for _, on := range []bool{false, true} {
		resp, err := http.Post(srv.URL+"/api/sounds/wake", "application/json", strings.NewReader(fmt.Sprintf(`{"on":%v}`, on)))
		if err != nil || resp.StatusCode != 200 || ta.st.Voice().WakeSilent == on {
			t.Fatalf("on=%v: %v %v, silent %v", on, resp.Status, err, ta.st.Voice().WakeSilent)
		}
		v.chime()
		if _, err := os.Stat(log); (err == nil) != on {
			t.Fatalf("on=%v, but played=%v", on, err == nil)
		}
	}
}

// A file put there by hand in another format is not played as noise.
func TestWakeSoundForeignFile(t *testing.T) {
	soundsIn(t)
	os.MkdirAll(soundDir(), 0o755)
	os.WriteFile(filepath.Join(soundDir(), "tone-wake.wav"), sineWAV(44100, 1, 16, 1, 500), 0o644)
	if !bytes.Equal(wakeSound(false), toneBytes(toneWake)) {
		t.Fatal("foreign format played raw")
	}
}
