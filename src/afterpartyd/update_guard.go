package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Guard for the restart after an update (started by apply-update.sh: afterpartyd -update-guard <pid of the script>).
//
// On a speaker, a program the script had started hung before it did anything, with the hook and all services already
// stopped: the speaker stayed silent until the hardware watchdog restarted it. The guard looks at the processes below
// the script every few seconds. One that has had no child of its own for guardMax is a step that hangs: it is
// killed and named in hook.log, and the script carries on (every step there may fail). It is a program of its own, not
// a loop in the shell, because each pause of a shell loop starts a program that could hang the same way.
//
// The new hook and the services are not below the script (boot.sh starts the hook with setsid and ends), so they are
// never touched. The guard ends with the script.

const (
	guardTick = 5 * time.Second
	guardMax  = 60 * time.Second // the slowest single steps seen on a speaker took well under 10 s
	guardLife = 20 * time.Minute
)

type procInfo struct {
	pid, ppid int
	start     string // start time in ticks: tells a reused number apart
	name      string
	state     string
}

// readProcs: all processes below root (/proc).
func readProcs(root string) map[int]procInfo {
	out := map[int]procInfo{}
	files, _ := filepath.Glob(filepath.Join(root, "[0-9]*", "stat"))
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		if p, ok := parseStat(string(b)); ok {
			out[p.pid] = p
		}
	}
	return out
}

// parseStat: "pid (name) state ppid ..."; the name may itself contain spaces and brackets.
func parseStat(s string) (p procInfo, ok bool) {
	a, z := strings.IndexByte(s, '('), strings.LastIndexByte(s, ')')
	if a < 1 || z < a {
		return p, false
	}
	f := strings.Fields(s[z+1:])
	if len(f) < 20 {
		return p, false
	}
	var e1, e2 error
	p.pid, e1 = strconv.Atoi(strings.TrimSpace(s[:a]))
	p.ppid, e2 = strconv.Atoi(f[1])
	p.name, p.state, p.start = s[a+1:z], f[0], f[19]
	return p, e1 == nil && e2 == nil
}

// leavesBelow: living processes below top that have no living child, without skip (the guard itself).
func leavesBelow(ps map[int]procInfo, top, skip int) []procInfo {
	parent := map[int]bool{}
	for _, p := range ps {
		if p.state != "Z" && p.pid != skip {
			parent[p.ppid] = true
		}
	}
	var out []procInfo
	for _, p := range ps {
		if p.pid == top || p.pid == skip || p.state == "Z" || parent[p.pid] {
			continue
		}
		for q, n := p, 0; n < 64; n++ { // up to the script; the limit guards against a loop in a torn reading
			if q.ppid == top {
				out = append(out, p)
				break
			}
			up, ok := ps[q.ppid]
			if !ok {
				break
			}
			q = up
		}
	}
	return out
}

type stepGuard struct {
	top   procInfo
	max   time.Duration
	since map[string]time.Time // leaf (pid and start time) -> seen as a leaf without a break since
}

// hung: leaves that have been there without a break for max.
func (g *stepGuard) hung(leaves []procInfo, now time.Time) (out []procInfo) {
	next := map[string]time.Time{}
	for _, p := range leaves {
		k := strconv.Itoa(p.pid) + "/" + p.start
		t, ok := g.since[k]
		if !ok {
			t = now
		}
		next[k] = t
		if now.Sub(t) >= g.max {
			out = append(out, p)
		}
	}
	g.since = next
	return out
}

func runUpdateGuard(pid int, tick, max, life time.Duration) {
	top, ok := readProcs("/proc")[pid]
	if !ok {
		return
	}
	g := &stepGuard{top: top, max: max, since: map[string]time.Time{}}
	told := map[string]bool{}
	for end := time.Now().Add(life); time.Now().Before(end); time.Sleep(tick) {
		ps := readProcs("/proc")
		if p, ok := ps[pid]; !ok || p.start != top.start || p.state == "Z" {
			return
		}
		for _, p := range g.hung(leavesBelow(ps, pid, os.Getpid()), time.Now()) {
			if k := strconv.Itoa(p.pid) + "/" + p.start; !told[k] {
				told[k] = true
				updateLog(fmt.Sprintf("step hung for %d s, stopped: %s (pid %d, state %s)", int(max.Seconds()), stepName(p), p.pid, p.state))
			}
			syscall.Kill(p.pid, syscall.SIGKILL)
		}
	}
}

// stepName: program and arguments, shortened; a program that hangs while it starts may show only its name.
func stepName(p procInfo) string {
	b, _ := os.ReadFile(filepath.Join("/proc", strconv.Itoa(p.pid), "cmdline"))
	s := strings.TrimSpace(strings.ReplaceAll(string(b), "\x00", " "))
	if s == "" {
		return p.name
	}
	if len(s) > 120 {
		s = s[:120]
	}
	return p.name + ": " + s
}

// updateLog: a line in hook.log in the form apply-update.sh writes.
func updateLog(msg string) {
	f, err := os.OpenFile(hookLog, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s update: %s\n", time.Now().Format("2006-01-02 15:04:05"), msg)
}
