package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

const (
	passEvery = 10   // seconds between passes without an event (settings changed by hand, services taken over)
	early     = 120  // an end within this many seconds of the start is a failure
	stable    = 300  // running this long: earlier failures are forgotten
	hungAfter = 60   // afterpartyd's tick has not changed for this long: it hangs
	firstWait = 30   // pause after the first failure; doubles up to maxWait
	maxWait   = 1800 // the update watch in the hook goes back to the previous version at three failures
	killAfter = 5 * time.Second
	stuck     = 240 // the watcher at one run, or the services at one round, for longer: keeper ends, the hook starts a new one
)

// state is /run/afterparty-svc-<name>.state: "<failures> <next attempt> <started, 0 = not running> <restarts>", times in
// seconds since the speaker was switched on (the clock jumps after the start). The web page and the hook read it.
type state struct{ fails, next, started, restarts int }

type keeper struct {
	starting             sync.Mutex   // held from starting a service until its pid is written
	quitting             atomic.Bool  // nothing starts any more
	passed               atomic.Int64 // uptime of the last finished round
	watching             atomic.Int64 // since when (uptime) the watcher has been at it, 0 = not now
	dir, run, uptimeFile string
	ended                chan int     // pid of a child that ended
	children             map[int]bool // started by this keeper and not reaped yet
	stopping             map[string]int
	tick                 string // afterpartyd's last tick and when it was first seen
	tickSince            int
	wakeAt               int
}

func newKeeper(dir, run, uptimeFile string) *keeper {
	return &keeper{dir: dir, run: run, uptimeFile: uptimeFile, ended: make(chan int, 64), children: map[int]bool{}, stopping: map[string]int{}}
}

func (k *keeper) uptime() int {
	b, _ := os.ReadFile(k.uptimeFile)
	s, _, _ := strings.Cut(string(b), ".")
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
}

func (k *keeper) file(name, kind string) string {
	return filepath.Join(k.run, "afterparty-svc-"+name+"."+kind)
}

func (k *keeper) logf(format string, a ...any) {
	f, err := os.OpenFile(filepath.Join(k.dir, "hook.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s %s\n", time.Now().Format("2006-01-02 15:04:05"), fmt.Sprintf(format, a...))
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

// readWord reads a small file of our own. In /run any program may put something under our names: a link, or a pipe that
// would hold us up forever. That counts as not there; the hook moves it aside.
func readWord(p string) string {
	fi, err := os.Lstat(p)
	if err != nil || !fi.Mode().IsRegular() {
		return ""
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); !ok || int(st.Uid) != os.Geteuid() {
		return ""
	}
	b, _ := os.ReadFile(p)
	return strings.TrimSpace(string(b))
}

// write replaces a file in /run in one step: readers never see it half written. It is prepared in the folder that only root
// may write to: next to it, another program could block the name.
func write(p, s string) {
	tmp := filepath.Join(filepath.Dir(p), "afterparty", filepath.Base(p)+".new")
	os.Remove(tmp)
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644) // only a new file, nothing planted there
	if err != nil {
		return
	}
	_, err = f.WriteString(s + "\n")
	if cerr := f.Close(); err == nil && cerr == nil {
		if os.Rename(tmp, p) != nil { // a folder of another program has the name: aside with it, and at once ours
			os.Rename(p, fmt.Sprint(filepath.Dir(tmp), "/refused-", filepath.Base(p), "-", time.Now().UnixNano()))
			os.Rename(tmp, p)
		}
	}
}

func (k *keeper) readState(name string) state {
	var s state
	fmt.Sscan(readWord(k.file(name, "state")), &s.fails, &s.next, &s.started, &s.restarts)
	return s
}

func (k *keeper) writeState(name string, s state) {
	line := fmt.Sprint(s.fails, " ", s.next, " ", s.started, " ", s.restarts)
	if readWord(k.file(name, "state")) != line {
		write(k.file(name, "state"), line)
	}
}

// alive: a child of ours is alive until it has been reaped; for one taken over, ask the kernel.
func (k *keeper) alive(pid int) bool {
	return pid > 1 && (k.children[pid] || syscall.Kill(pid, 0) == nil)
}

func (k *keeper) pid(name string) int {
	n, _ := strconv.Atoi(readWord(k.file(name, "pid")))
	return n
}

// quit ends keeper, but never between a service's start and its pid file: nobody would know that service.
func (k *keeper) quit() {
	k.quitting.Store(true) // before the lock: the round going on could otherwise get it first, again and again
	k.starting.Lock()
	os.Exit(0)
}

// hangs: a round, or a run of the hook's steps, takes far too long.
func (k *keeper) hangs() bool {
	now, watching := k.uptime(), int(k.watching.Load())
	return now-int(k.passed.Load()) > stuck || watching > 0 && now-watching > stuck
}

// due: a waiting service's pause is over.
func (k *keeper) due() bool { return k.wakeAt > 0 && k.uptime() >= k.wakeAt }

// pass brings every service to where it should be, and leaves a sign of life for the hook.
func (k *keeper) pass() {
	k.reap()
	k.wakeAt = 0
	cfg := readConfig(filepath.Join(k.dir, "config"))
	for _, s := range readServices(filepath.Join(k.dir, "services")) {
		k.tend(s, cfg)
	}
	k.passed.Store(int64(k.uptime()))
	if !k.hangs() {
		// the hardware watchdog restarts the speaker when this gets old
		write(filepath.Join(k.run, "afterparty-hook.alive"), strconv.Itoa(k.uptime()))
	}
}

func (k *keeper) reap() {
	for {
		select {
		case pid := <-k.ended:
			delete(k.children, pid)
		default:
			return
		}
	}
}

func (k *keeper) tend(s service, cfg map[string]string) {
	pid, st, now := k.pid(s.name), k.readState(s.name), k.uptime()
	running := k.alive(pid)
	switch {
	case !s.enabled(cfg):
		k.switchOff(s, pid, running, st)
		return
	case !s.installed(filepath.Join(k.dir, "bin")):
		if readWord(k.file(s.name, "mode")) != "missing" {
			k.logf("Service %s: program missing (%s)", s.name, s.requirement)
			write(k.file(s.name, "mode"), "missing")
		}
		return
	}
	os.Remove(k.file(s.name, "mode"))
	if running && s.name == "afterpartyd" && k.hung(now) {
		k.stopHung(s.name, pid, now)
		running = false
	}
	if running {
		if st.fails > 0 && now-st.started > stable && !k.watched(s.name) {
			k.writeState(s.name, state{started: st.started, restarts: st.restarts})
		}
		return
	}
	if st.started > 0 {
		st = k.afterEnd(s.name, st, now)
	}
	old := k.alive(k.stopping[s.name])
	if now < st.next || old {
		k.writeState(s.name, st)
		if old {
			k.wakeSoonest(now + 1)
		}
		k.wakeSoonest(st.next)
		return
	}
	delete(k.stopping, s.name)
	k.start(s, st, now)
}

func (k *keeper) wakeSoonest(t int) {
	if t > 0 && (k.wakeAt == 0 || t < k.wakeAt) {
		k.wakeAt = t
	}
}

func (k *keeper) switchOff(s service, pid int, running bool, st state) {
	if running {
		syscall.Kill(pid, syscall.SIGTERM)
		k.stopping[s.name] = pid // switched on again at once: wait for its end first
		k.logf("Service %s switched off", s.name)
	} else if !k.alive(k.stopping[s.name]) {
		delete(k.stopping, s.name) // its number may belong to another program by the time it is switched on again
	}
	os.Remove(k.file(s.name, "pid"))
	k.writeState(s.name, state{restarts: st.restarts})
	if readWord(k.file(s.name, "mode")) != "off" {
		write(k.file(s.name, "mode"), "off")
	}
}

// watched: after an update every end of afterpartyd counts, also a late one. Otherwise a version that dies every few
// minutes would stay.
func (k *keeper) watched(name string) bool {
	return name == "afterpartyd" && exists(filepath.Join(k.dir, "update-pending"))
}

// afterEnd: a service that ran has ended. On purpose (.expected: the web page restarts it) counts as nothing.
func (k *keeper) afterEnd(name string, st state, now int) state {
	ran := now - st.started
	hung := exists(k.file(name, "hung"))
	os.Remove(k.file(name, "hung"))
	st.started, st.next = 0, 0
	if exists(k.file(name, "expected")) {
		os.Remove(k.file(name, "expected"))
		return st
	}
	if ran >= early && !hung && !k.watched(name) {
		st.fails = 0
		k.logf("Service %s exited", name)
		return st
	}
	st.fails++
	wait := 0
	if ran < early || st.fails > 1 { // a first late end needs no pause
		wait = min(firstWait<<min(st.fails-1, 10), maxWait)
	}
	st.next = now + wait
	k.logf("Service %s keeps dying (%d x): next attempt in %d s", name, st.fails, wait)
	return st
}

func (k *keeper) start(s service, st state, now int) {
	logDir := filepath.Join(k.dir, "log")
	os.MkdirAll(logDir, 0o755)
	out, err := os.OpenFile(filepath.Join(logDir, s.name+".log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err == nil {
		defer out.Close()
	}
	cmd := exec.Command(s.path)
	cmd.Stdout, cmd.Stderr = out, out
	if err != nil {
		cmd.Stdout, cmd.Stderr = nil, nil // no log is no reason for no music
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	os.Remove(k.file(s.name, "expected")) // left over from an update
	os.Remove(k.file(s.name, "hung"))
	if s.name == "afterpartyd" {
		k.tick = "" // the time without it is no hang
	}
	if exists(k.file(s.name, "state")) {
		st.restarts++
	}
	k.starting.Lock()
	defer k.starting.Unlock()
	if k.quitting.Load() {
		return
	}
	if err := cmd.Start(); err != nil {
		st = k.afterEnd(s.name, state{fails: st.fails, started: now, restarts: st.restarts}, now)
		k.logf("Service %s: %v", s.name, err)
		k.writeState(s.name, st)
		k.wakeSoonest(st.next)
		return
	}
	pid := cmd.Process.Pid
	k.children[pid] = true
	go func() { cmd.Wait(); k.ended <- pid }()
	write(k.file(s.name, "pid"), strconv.Itoa(pid))
	k.writeState(s.name, state{fails: st.fails, started: max(now, 1), restarts: st.restarts})
	k.logf("Service %s started (pid %d)", s.name, pid)
}

// hung: afterpartyd writes its tick every 5 s. Measured in time since switching on, from when this content was first seen;
// before the first tick never.
func (k *keeper) hung(now int) bool {
	t := readWord(filepath.Join(k.run, "afterparty", "alarm.tick"))
	if t == "" {
		return false
	}
	if t != k.tick {
		k.tick, k.tickSince = t, now
		return false
	}
	return now-k.tickSince > hungAfter
}

func (k *keeper) stopHung(name string, pid, now int) {
	k.logf("Service %s: no scheduler tick for %d s - stopping it (counts as a failure)", name, now-k.tickSince)
	write(k.file(name, "hung"), "")
	k.tick = ""
	k.stopping[name] = pid // should it survive even SIGKILL (stuck in the kernel), no second one starts beside it
	syscall.Kill(pid, syscall.SIGTERM)
	for end := time.Now().Add(killAfter); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if k.reap(); !k.alive(pid) {
			return
		}
	}
	syscall.Kill(pid, syscall.SIGKILL)
	for i := 0; i < 20 && k.alive(pid); i++ {
		time.Sleep(50 * time.Millisecond)
		k.reap()
	}
}
