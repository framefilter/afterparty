package main

import (
	"os/exec"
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
