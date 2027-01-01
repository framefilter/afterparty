package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSendspinFinder(t *testing.T) {
	a, b := foundService{Name: "A", Host: "192.0.2.1", Port: 8927}, foundService{Name: "B", Host: "192.0.2.2", Port: 8927}
	for _, c := range []struct {
		name, kept string
		results    [][]foundService
		want, file string
	}{
		{"found at once", "", [][]foundService{{a}}, "192.0.2.1:8927", "192.0.2.1:8927"},
		{"found later", "", [][]foundService{{}, {}, {}, {}, {b}}, "192.0.2.2:8927", "192.0.2.2:8927"},
		{"several: the one from last time", "192.0.2.2:8927", [][]foundService{{a, b}}, "192.0.2.2:8927", "192.0.2.2:8927"},
		{"moved", "192.0.2.9:8927", [][]foundService{{}, {a}, {a}}, "192.0.2.1:8927", "192.0.2.1:8927"},
		{"one answer without it", "192.0.2.2:8927", [][]foundService{{a}, {a, b}}, "192.0.2.2:8927", "192.0.2.2:8927"},
		{"search finds nothing", "192.0.2.9:8927", [][]foundService{{}, {}, {}}, "192.0.2.9:8927", "192.0.2.9:8927"},
		{"kept file damaged", "$(reboot)", [][]foundService{{}, {}, {}, {}, {a}}, "192.0.2.1:8927", "192.0.2.1:8927"},
	} {
		f := &sendspinFinder{file: filepath.Join(t.TempDir(), "s"), pause: time.Millisecond, tries: 3}
		if c.kept != "" {
			os.WriteFile(f.file, []byte(c.kept+"\n"), 0o600)
		}
		n := 0
		f.search = func() ([]foundService, error) {
			if n >= len(c.results) {
				t.Fatalf("%s: searches too often", c.name)
			}
			n++
			return c.results[n-1], errors.New("x")
		}
		var say strings.Builder
		if got := f.find(&say); got != c.want {
			t.Errorf("%s: %q", c.name, got)
		}
		if got, _ := os.ReadFile(f.file); strings.TrimSpace(string(got)) != c.file {
			t.Errorf("%s: kept %q", c.name, got)
		}
		if strings.Count(say.String(), "\n") > 2 {
			t.Errorf("%s: talks too much: %s", c.name, say.String())
		}
	}
}

func TestSendspinMoved(t *testing.T) {
	now := time.Date(2027, 1, 1, 10, 0, 0, 0, time.UTC)
	started := make(chan string, 4)
	found := []foundService{{Name: "A", Host: "192.0.2.1", Port: 8927}}
	searches := make(chan bool, 9)
	m := &sendspinMoved{cfg: &shellConfig{path: filepath.Join(t.TempDir(), "config")}, now: func() time.Time { return now },
		find:    &sendspinFinder{file: filepath.Join(t.TempDir(), "s"), tries: 3, search: func() ([]foundService, error) { searches <- true; return found, nil }},
		restart: func(n string) error { started <- n; return nil }}
	away := func() (restarted bool) { // one period without the server
		m.seen(false)
		now = now.Add(sendspinAway)
		m.seen(false)
		select {
		case <-searches:
		case <-time.After(200 * time.Millisecond):
			return false
		}
		for m.busy.Load() {
			time.Sleep(time.Millisecond)
		}
		for len(searches) > 0 {
			<-searches
		}
		return len(started) > 0 && <-started == "sendspin"
	}
	os.WriteFile(m.find.file, []byte("192.0.2.1:8927\n"), 0o600)
	if away() {
		t.Fatal("started again although the server is where it was")
	}
	os.WriteFile(m.find.file, []byte("192.0.2.9:8927\n"), 0o600)
	if !away() {
		t.Fatal("does not follow the server")
	}
	m.seen(true)
	now = now.Add(time.Hour)
	m.seen(true)
	m.seen(false)
	if len(searches) != 0 {
		t.Fatal("searches although connected")
	}
	m.cfg.Set(map[string]string{"SENDSPIN_SERVER": "192.0.2.9:8927"})
	if away() || len(searches) != 0 {
		t.Fatal("a server set by hand is not replaced")
	}
}
