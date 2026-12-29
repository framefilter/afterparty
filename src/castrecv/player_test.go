package main

import (
	"os/exec"
	"strings"
	"testing"
	"time"
)

// LOAD mit Tab, Anführungszeichen oder fremdem Schema erreicht gst-launch nie (Pipeline-Einschleusung).
func TestLoadRejectsBadURL(t *testing.T) {
	for _, u := range []string{"", "http://x/a\t!\tfilesink\tlocation=/tmp/p", "http://x/a\" ! fakesink \"", "file:///etc/shadow"} {
		runs := 0
		p := newPlayer("null", func() {})
		p.gst = func(url, sink string) *exec.Cmd {
			runs++
			return exec.Command("true")
		}
		err := p.load(nil, u)
		if err == nil || runs != 0 || p.state != "IDLE" || p.sessionID != 0 {
			t.Errorf("%q: err=%v gst-Aufrufe=%d state=%q session=%d", u, err, runs, p.state, p.sessionID)
		}
	}
}

// -player-uid: gst-launch (wertet fremde Medien aus) läuft ohne root, mit eigenem HOME für den GStreamer-Plugin-Cache.
func TestPlayerRunsAsUser(t *testing.T) {
	var got *exec.Cmd
	p := newPlayer("null", func() {})
	p.uid, p.home = 23456, "/run/afterparty-cast/home"
	p.gst = func(url, sink string) *exec.Cmd {
		got = exec.Command("true")
		return got
	}
	if err := p.load(nil, "http://example.org/a.mp3"); err != nil || got == nil {
		t.Fatalf("load: %v", err)
	}
	c := got.SysProcAttr.Credential
	if c == nil || c.Uid != 23456 || c.Gid != 23456 || len(c.Groups) != 0 {
		t.Errorf("Credential = %+v", c)
	}
	env := strings.Join(got.Env, "\n")
	for _, w := range []string{"HOME=/run/afterparty-cast/home", "GST_REGISTRY=/run/afterparty-cast/home/gst-registry.bin"} {
		if !strings.Contains(env, w) {
			t.Errorf("Umgebung ohne %s", w)
		}
	}
}

// Ohne -player-uid bleibt alles wie bisher (root).
func TestPlayerDefaultRoot(t *testing.T) {
	var got *exec.Cmd
	p := newPlayer("null", func() {})
	p.gst = func(url, sink string) *exec.Cmd {
		got = exec.Command("true")
		return got
	}
	p.load(nil, "http://example.org/a.mp3")
	if got == nil || got.SysProcAttr.Credential != nil {
		t.Errorf("Credential ohne -player-uid: %+v", got.SysProcAttr)
	}
}

// A player that ignores SIGTERM is killed; one that ends by itself is left alone. Output after an overlong line is
// still read, so the player does not block on a full pipe.
func TestStubbornPlayerKilled(t *testing.T) {
	old := killAfter
	killAfter = 300 * time.Millisecond
	defer func() { killAfter = old }()
	p := newPlayer("null", func() {})
	p.gst = func(url, sink string) *exec.Cmd {
		return exec.Command("sh", "-c", `trap "" TERM; echo "Setting pipeline to PLAYING"; while :; do sleep 0.05; done`)
	}
	if err := p.load(nil, "http://example.org/a.mp3"); err != nil {
		t.Fatal(err)
	}
	playing := func() bool { p.mu.Lock(); defer p.mu.Unlock(); return p.state == "PLAYING" }
	for i := 0; i < 100 && !playing(); i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if !playing() {
		t.Fatal("not started")
	}
	p.mu.Lock()
	done := p.done
	p.mu.Unlock()
	p.stop()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("still running")
	}
}

func TestLongLineDoesNotBlockPlayer(t *testing.T) {
	p := newPlayer("null", func() {})
	p.gst = func(url, sink string) *exec.Cmd {
		return exec.Command("sh", "-c", `head -c 400000 /dev/zero | tr "\\0" x; echo; head -c 400000 /dev/zero | tr "\\0" y`)
	}
	if err := p.load(nil, "http://example.org/a.mp3"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-p.done:
	case <-time.After(10 * time.Second):
		p.stop()
		t.Fatal("player blocked on its output")
	}
}
