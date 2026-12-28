package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseStat(t *testing.T) {
	p, ok := parseStat("42 (a (b) c) R 7 1 1 0 -1 4 0 0 0 0 1 2 0 0 20 0 1 0 9876 1 2")
	if !ok || p.pid != 42 || p.ppid != 7 || p.name != "a (b) c" || p.state != "R" || p.start != "9876" {
		t.Fatalf("%+v %v", p, ok)
	}
	for _, s := range []string{"", "42", "42 (x) R 7", "x (y) R z 1 1 0 -1 4 0 0 0 0 1 2 0 0 20 0 1 0 9 1"} {
		if _, ok := parseStat(s); ok {
			t.Errorf("accepted %q", s)
		}
	}
}

func TestLeavesBelow(t *testing.T) {
	ps := map[int]procInfo{}
	for _, p := range []procInfo{{pid: 10, ppid: 1}, {pid: 11, ppid: 10, name: "boot"}, {pid: 12, ppid: 11, name: "cat"},
		{pid: 13, ppid: 10, name: "guard"}, {pid: 14, ppid: 10, name: "dead", state: "Z"},
		{pid: 20, ppid: 1, name: "hook"}, {pid: 21, ppid: 20, name: "service"}} {
		ps[p.pid] = p
	}
	l := leavesBelow(ps, 10, 13)
	if len(l) != 1 || l[0].name != "cat" {
		t.Fatalf("only the hanging step, never the hook or a service: %+v", l)
	}
}

func TestStepGuardWaits(t *testing.T) {
	g := &stepGuard{max: time.Minute, since: map[string]time.Time{}}
	t0, a := time.Now(), []procInfo{{pid: 5, start: "1"}}
	g.hung(a, t0)
	if h := g.hung(a, t0.Add(59*time.Second)); len(h) != 0 {
		t.Fatal("too early")
	}
	if h := g.hung([]procInfo{{pid: 5, start: "2"}}, t0.Add(61*time.Second)); len(h) != 0 {
		t.Fatal("a reused number counts anew")
	}
	g.hung(nil, t0.Add(70*time.Second)) // had a child in between: counts anew
	if h := g.hung(a, t0.Add(80*time.Second)); len(h) != 0 {
		t.Fatal("a break counts anew")
	}
	if h := g.hung(a, t0.Add(141*time.Second)); len(h) != 1 {
		t.Fatal("not found")
	}
}

// The script carries on once its hung step is stopped; a process outside of it stays.
func TestUpdateGuardStopsStep(t *testing.T) {
	dir, old := t.TempDir(), hookLog
	hookLog = filepath.Join(dir, "hook.log")
	defer func() { hookLog = old }()
	out := filepath.Join(dir, "out")
	other := exec.Command("sleep", "30")
	if err := other.Start(); err != nil {
		t.Skip(err)
	}
	defer func() { other.Process.Kill(); other.Wait() }()
	c := exec.Command("sh", "-c", `sleep 29; echo "after" > "$1"`, "sh", out)
	if err := c.Start(); err != nil {
		t.Skip(err)
	}
	done := make(chan struct{})
	go func() { c.Wait(); close(done) }()
	fin := make(chan struct{})
	go func() {
		runUpdateGuard(c.Process.Pid, 20*time.Millisecond, 300*time.Millisecond, 15*time.Second)
		close(fin)
	}()
	for _, ch := range []chan struct{}{done, fin} {
		select {
		case <-ch:
		case <-time.After(12 * time.Second):
			t.Fatal("script still hangs, or the guard did not end with it")
		}
	}
	if b, _ := os.ReadFile(out); strings.TrimSpace(string(b)) != "after" {
		t.Errorf("script did not carry on: %q", b)
	}
	if b, _ := os.ReadFile(hookLog); !strings.Contains(string(b), "stopped: sleep: sleep 29") {
		t.Errorf("not logged: %q", b)
	}
	if p, ok := readProcs("/proc")[other.Process.Pid]; !ok || p.state == "Z" {
		t.Error("a process outside the script was stopped")
	}
}
