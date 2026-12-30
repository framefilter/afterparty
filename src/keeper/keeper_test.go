package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

type speaker struct {
	*keeper
	t *testing.T
}

func newSpeaker(t *testing.T) *speaker {
	d := t.TempDir()
	for _, p := range []string{"d/services", "d/bin", "r/afterparty"} {
		os.MkdirAll(filepath.Join(d, p), 0o755)
	}
	s := &speaker{newKeeper(filepath.Join(d, "d"), filepath.Join(d, "r"), filepath.Join(d, "uptime")), t}
	s.at(1000)
	t.Cleanup(func() {
		for pid := range s.children {
			syscall.Kill(-pid, syscall.SIGKILL)
		}
	})
	return s
}

func (s *speaker) at(sec int) {
	os.WriteFile(s.uptimeFile, []byte(strconv.Itoa(sec)+".50 9.00\n"), 0o644)
}
func (s *speaker) config(text string) {
	os.WriteFile(filepath.Join(s.dir, "config"), []byte(text), 0o644)
}
func (s *speaker) service(name, header, body string) {
	os.WriteFile(filepath.Join(s.dir, "services", name+".sh"), []byte("#!/bin/sh\n"+header+"\n"+body+"\n"), 0o755)
}
func (s *speaker) tickFile(text string) {
	os.WriteFile(filepath.Join(s.run, "afterparty", "alarm.tick"), []byte(text+"\n"), 0o644)
}
func (s *speaker) put(name, kind, text string) {
	os.WriteFile(s.file(name, kind), []byte(text+"\n"), 0o644)
}

func TestSignOfLifeCannotBeBlocked(t *testing.T) {
	s := newSpeaker(t)
	alive := filepath.Join(s.run, "afterparty-hook.alive")
	os.MkdirAll(alive+".new/x", 0o755)
	os.MkdirAll(alive+"/x", 0o755)
	s.passed.Store(1000)
	if s.pass(); readWord(alive) != "1000" {
		t.Errorf("sign of life: %q", readWord(alive))
	}
}

func TestStuckWatcherIsNoSignOfLife(t *testing.T) {
	s := newSpeaker(t)
	alive := filepath.Join(s.run, "afterparty-hook.alive")
	for _, c := range []struct {
		at, since int
		want      string
	}{{1000, 0, "1000"}, {1200, 1000, "1200"}, {1241, 1000, "1200"}, {1310, 0, "1310"}} {
		s.at(c.at)
		s.watching.Store(int64(c.since))
		if s.pass(); readWord(alive) != c.want {
			t.Errorf("at %d, busy since %d: %s, want %s", c.at, c.since, readWord(alive), c.want)
		}
	}
}

// end waits until the kernel has reported the end of pid.
func (s *speaker) end(pid int) {
	s.t.Helper()
	for i := 0; i < 200; i++ {
		if s.reap(); !s.alive(pid) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	s.t.Fatalf("pid %d still runs", pid)
}

func (s *speaker) kill(pid int) { syscall.Kill(-pid, syscall.SIGKILL); s.end(pid) }

func (s *speaker) want(name string, st state) {
	s.t.Helper()
	if got := s.readState(name); got != st {
		s.t.Fatalf("%s: state %+v, want %+v", name, got, st)
	}
}

func (s *speaker) log() string {
	b, _ := os.ReadFile(filepath.Join(s.dir, "hook.log"))
	return string(b)
}

func TestSwitches(t *testing.T) {
	cfg := func(s string) map[string]string {
		p := filepath.Join(t.TempDir(), "config")
		os.WriteFile(p, []byte(s), 0o644)
		return readConfig(p)
	}
	for _, c := range []struct {
		group, def, config string
		on                 bool
	}{
		{"core", "off", "", true},
		{"", "off", "", true},
		{"cast", "off", "", false},
		{"cast", "off", `SERVICE_CAST="on"`, true},
		{"cast", "off", "SERVICE_CAST='on' # wanted", true},
		{"upnp", "on", "SERVICE_UPNP=off # not wanted", false},
		{"upnp", "on", "#SERVICE_UPNP=off", true},
		{"cast", "on", "SERVICE_CAST=off\t# x", false},
		{"cast", "on", `export SERVICE_CAST="off"`, false},
		{"cast", "on", "SERVICE_CAST=off;", false},
		{"cast", "on", "SERVICE_CAST=\"off\"\r", false},
		{"odd-one", "on", `SERVICE_ODD_ONE="off"`, false},
		{"airplay", "on", `AIRPLAY="off"`, false},
		{"airplay", "on", "AIRPLAY=\"off\"\nSERVICE_AIRPLAY=\"on\"", true},
		{"spotify", "", "", true},
	} {
		if got := (service{group: c.group, def: c.def}).enabled(cfg(c.config)); got != c.on {
			t.Errorf("%s (default %q) with %q: %v", c.group, c.def, c.config, got)
		}
	}
}

func TestRequires(t *testing.T) {
	bin := t.TempDir()
	os.WriteFile(filepath.Join(bin, "own-only"), []byte("#!/bin/sh\n"), 0o755)
	for need, want := range map[string]bool{"": true, "sh": true, "own-only, sh": true, "nope-lf|sh cat": true, "nope-lf|nor-this": false, "sh nope-lf": false} {
		if got := (service{requirement: need}).installed(bin); got != want {
			t.Errorf("%q: %v", need, got)
		}
	}
}

func TestStartEnvironment(t *testing.T) {
	s := newSpeaker(t)
	s.service("a", "# default: on", "echo out; echo err >&2; exec sleep 60")
	s.service("off", "# group: cast\n# default: off", "exec sleep 60")
	s.service("gone", "# requires: nope-lf", "exec sleep 60")
	s.pass()
	pid := s.pid("a")
	if pid == 0 || !s.alive(pid) {
		t.Fatal("not started")
	}
	s.want("a", state{started: 1000})
	if g, _ := syscall.Getpgid(pid); g != pid {
		t.Error("not in a session of its own: it would end with the hook")
	}
	if readWord(s.file("off", "mode")) != "off" || readWord(s.file("gone", "mode")) != "missing" || s.pid("off")+s.pid("gone") != 0 {
		t.Error("switched off or missing service: wrong mode or started")
	}
	s.pass()
	s.pass()
	if n := strings.Count(s.log(), "program missing"); n != 1 {
		t.Errorf("missing program logged %d times", n)
	}
	if s.pid("a") != pid {
		t.Error("a running service was started again")
	}
	time.Sleep(100 * time.Millisecond)
	if b, _ := os.ReadFile(filepath.Join(s.dir, "log", "a.log")); string(b) != "out\nerr\n" {
		t.Errorf("log: %q", b)
	}
}

func TestBackoff(t *testing.T) {
	s := newSpeaker(t)
	s.service("a", "", "exit 1")
	now := 1000
	for i, wait := range []int{30, 60, 120, 240, 480, 960, 1800, 1800} {
		s.pass()
		s.end(s.pid("a"))
		s.pass()
		s.want("a", state{fails: i + 1, next: now + wait, restarts: i})
		s.at(now + wait - 1)
		if s.due() {
			t.Fatal("due too early")
		}
		now += wait
		s.at(now)
		if !s.due() {
			t.Fatal("not due when the pause is over")
		}
	}
}

// A service that ran for a while starts again at once; one that runs 5 minutes has its failures forgotten.
func TestLateEnd(t *testing.T) {
	s := newSpeaker(t)
	s.service("a", "", "exec sleep 60")
	s.pass()
	s.at(1200)
	s.kill(s.pid("a"))
	s.pass()
	s.want("a", state{started: 1200, restarts: 1})
	s.put("a", "state", "2 0 1200 3")
	s.at(1500)
	s.pass()
	s.want("a", state{fails: 2, started: 1200, restarts: 3})
	s.at(1501)
	s.pass()
	s.want("a", state{started: 1200, restarts: 3})
}

func TestEndOnPurpose(t *testing.T) {
	s := newSpeaker(t)
	s.service("a", "", "exec sleep 60")
	s.pass()
	s.put("a", "expected", "")
	s.kill(s.pid("a"))
	s.pass()
	s.want("a", state{started: 1000, restarts: 1})
	if exists(s.file("a", "expected")) {
		t.Error("the mark stays: it would excuse the next failure")
	}
}

// After an update every end of afterpartyd counts, also a late one, and running for 5 minutes forgets nothing.
func TestAfterUpdate(t *testing.T) {
	s := newSpeaker(t)
	s.service("afterpartyd", "# group: core", "exec sleep 60")
	s.service("other", "", "exec sleep 60")
	os.WriteFile(filepath.Join(s.dir, "update-pending"), nil, 0o644)
	s.pass()
	s.at(1200)
	s.kill(s.pid("afterpartyd"))
	s.kill(s.pid("other"))
	s.pass()
	s.want("afterpartyd", state{fails: 1, next: 1200, started: 1200, restarts: 1}.running())
	s.want("other", state{started: 1200, restarts: 1})
	s.at(1600)
	s.pass()
	if s.readState("afterpartyd").fails != 1 {
		t.Error("failure forgotten during the update watch")
	}
}

func (s state) running() state { s.next = 0; return s }

func TestSwitchOffAndOn(t *testing.T) {
	s := newSpeaker(t)
	s.service("a", "# group: cast\n# default: on", `trap 'sleep 0.3; exit 0' TERM; while :; do sleep 0.05; done`)
	s.pass()
	pid := s.pid("a")
	time.Sleep(100 * time.Millisecond)
	s.config(`SERVICE_CAST="off"`)
	s.pass()
	s.want("a", state{})
	if s.pid("a") != 0 || readWord(s.file("a", "mode")) != "off" {
		t.Error("pid or mode wrong after switching off")
	}
	s.config(`SERVICE_CAST="on"`)
	s.pass()
	if s.pid("a") != 0 {
		t.Fatal("second one started while the first still ends")
	}
	s.end(pid)
	s.pass()
	if s.pid("a") == 0 || exists(s.file("a", "mode")) {
		t.Fatal("not started again")
	}
}

// The number of a service that was switched off can belong to any program later: that must not keep it from starting.
func TestSwitchOnAfterPidReuse(t *testing.T) {
	s := newSpeaker(t)
	s.service("a", "# group: cast\n# default: on", "exec sleep 60")
	s.pass()
	pid := s.pid("a")
	s.config(`SERVICE_CAST="off"`)
	s.pass()
	s.end(pid)
	s.pass()
	if len(s.stopping) != 0 {
		t.Fatal("still waits for a number that is free again")
	}
}

// A hung afterpartyd that survives even SIGKILL: no second one beside it.
func TestHungCannotBeKilled(t *testing.T) {
	s := newSpeaker(t)
	s.service("afterpartyd", "# group: core", "exec sleep 60")
	s.pass()
	s.stopping["afterpartyd"] = os.Getpid() // stands for the one stuck in the kernel
	s.kill(s.pid("afterpartyd"))
	s.at(1100)
	s.pass()
	s.at(1200)
	s.pass()
	if n := strings.Count(s.log(), "afterpartyd started"); n != 1 {
		t.Fatalf("started %d times", n)
	}
	delete(s.stopping, "afterpartyd")
	s.pass()
	if s.readState("afterpartyd").started != 1200 {
		t.Fatal("not started once the old one is gone")
	}
}

// Once the stop signal is in, the round going on starts nothing more.
func TestNothingStartsWhileQuitting(t *testing.T) {
	s := newSpeaker(t)
	s.service("a", "", "exec sleep 60")
	s.quitting.Store(true)
	s.pass()
	if s.pid("a") != 0 || strings.Contains(s.log(), "started") {
		t.Fatal("started after the stop signal")
	}
}

// The next keeper, or the one after an update, takes over what runs.
func TestTakeOver(t *testing.T) {
	s := newSpeaker(t)
	s.service("a", "", "exec sleep 60")
	s.pass()
	pid := s.pid("a")
	next := &speaker{newKeeper(s.dir, s.run, s.uptimeFile), t}
	next.pass()
	if next.pid("a") != pid || len(next.children) != 0 {
		t.Fatal("started a second one")
	}
	s.kill(pid)
	next.pass()
	next.want("a", state{fails: 1, next: 1030})
}

func TestHung(t *testing.T) {
	s := newSpeaker(t)
	s.service("afterpartyd", "# group: core\n# requires: sh, sleep", "exec sleep 60")
	s.pass()
	pid := s.pid("afterpartyd")
	for _, c := range []struct {
		at   int
		tick string
	}{{1000, "01:00:00"}, {1040, "01:00:00"}, {1090, "01:00:40"}, {1100, "01:00:00"}, {1160, "01:00:00"}} {
		s.tickFile(c.tick)
		s.at(c.at)
		s.pass()
		if s.pid("afterpartyd") != pid || !s.alive(pid) {
			t.Fatalf("stopped at %d", c.at)
		}
	}
	s.at(1165)
	s.pass()
	if s.alive(pid) || !strings.Contains(s.log(), "afterpartyd: no scheduler tick for 65 s") {
		t.Fatal("hung, but not stopped")
	}
	if st := s.readState("afterpartyd"); st.fails != 1 {
		t.Fatalf("not counted: %+v", st)
	}
	// down for longer than a minute, then a round before the first new tick: no hang
	s.at(1400)
	s.pass()
	pid = s.pid("afterpartyd")
	s.at(1402)
	s.pass()
	if !s.alive(pid) || s.pid("afterpartyd") != pid {
		t.Fatal("just started, taken for hung")
	}
}

// Planted by another program: links are not followed, a pipe does not hold keeper up.
func TestPlantedFiles(t *testing.T) {
	s := newSpeaker(t)
	s.service("a", "", "exec sleep 60")
	victim := filepath.Join(t.TempDir(), "victim")
	os.WriteFile(victim, []byte("7\n"), 0o644)
	os.Symlink(victim, s.file("a", "pid"))
	os.Symlink(victim, s.file("a", "pid.new"))
	syscall.Mkfifo(s.file("a", "state"), 0o666)
	done := make(chan bool)
	go func() { s.pass(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("held up by a pipe")
	}
	if readWord(victim) != "7" || s.pid("a") < 2 {
		t.Fatal("link followed, or service not started")
	}
}

func TestScriptThatCannotStart(t *testing.T) {
	s := newSpeaker(t)
	os.WriteFile(filepath.Join(s.dir, "services", "a.sh"), []byte("#!/nope/sh\n"), 0o755)
	s.pass()
	s.want("a", state{fails: 1, next: 1030})
	if !strings.Contains(s.log(), "Service a:") {
		t.Error(fmt.Sprintf("reason not logged: %q", s.log()))
	}
}
