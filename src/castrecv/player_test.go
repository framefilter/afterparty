package main

import (
	"os/exec"
	"strings"
	"testing"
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
