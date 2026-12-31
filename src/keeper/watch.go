package main

import (
	"bytes"
	"context"
	"fmt"
	"hash/fnv"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
)

const (
	lookEvery  = 10 * time.Second // look whether anything changed: only reads, no processes
	mendAgain  = 30 * time.Second // not settled (own SSH down), or a quiet start under way
	mendAnyway = 10 * time.Minute // even if nothing seems to have changed
	mendLimit  = 3 * time.Minute  // a run that takes longer hangs
	netEvery   = 6 * time.Hour    // name in the router, clock; until there is a network, every mendAgain
	logLimit   = 1 << 20          // a log over this size is due for trimming
)

// watcher runs the steps that keep the speaker as it should be (hook.sh --mend: firewall, SSH as set, Harman's own SSH, adb
// and factory reset off, protected folders, Bluetooth radio, IPv6 off, DNS copies, kernel settings, replaced sounds, the
// hardware watchdog's feeder, logs that grew too long). The shell loop ran them every 30 seconds, over 100 processes each time, nearly always to find that nothing had changed.
//
// It knows nothing about how things should be, only what those steps look at: if all of that is as it was when they last
// ran through without changing anything, they would do nothing again.
type watcher struct {
	dir, run string
	root     string // "" on the speaker; a folder in tests
	mend     func() bool
	net      func() bool            // hook.sh --net: name in the router, clock
	filter   func() (string, error) // state of the packet filter
	netAt    time.Time
	limit    time.Duration
	timeouts map[string]int // runs in a row that hung, per mode
	giveUp   func()         // end keeper, so that the hook takes over
	now      func() time.Time
	seen     uint64 // what everything looked like after the last run
	ran      time.Time
	settled  bool
	wake     chan bool
	busy     func(bool) // a round begins or goes on, or is over
	logf     func(string, ...any)
}

func newWatcher(k *keeper, root string) *watcher {
	w := &watcher{limit: mendLimit, timeouts: map[string]int{}, dir: k.dir, run: k.run, root: root, now: time.Now, wake: make(chan bool, 1), logf: k.logf}
	w.mend = func() bool { return w.runHook("--mend") }
	w.net = func() bool { return w.runHook("--net") }
	w.filter = filterTable
	w.giveUp = func() { os.Exit(1) }
	w.busy = func(on bool) {
		if on {
			k.watching.Store(int64(k.uptime()))
		} else {
			k.watching.Store(0)
		}
	}
	return w
}

func (w *watcher) loop() {
	runtime.LockOSThread() // mend ends with this thread's death (Pdeathsig), so with keeper
	tick := time.NewTicker(lookEvery)
	for {
		w.round()
		w.network()
		select {
		case <-tick.C:
		case <-w.wake:
		}
	}
}

func (w *watcher) poke() {
	select {
	case w.wake <- true:
	default:
	}
}

// round runs the steps if something changed, and again until a run changes nothing: only then is it certain that nothing
// changed while they ran.
func (w *watcher) round() {
	w.busy(true)
	defer w.busy(false)
	if !w.needed(w.fingerprint()) {
		return
	}
	for i := 0; i < 3; i++ {
		w.busy(true)
		before := w.fingerprint()
		w.settled = w.mend()
		w.ran = w.now()
		w.seen = w.fingerprint()
		if w.seen == before || !w.settled {
			return
		}
	}
}

// network: once there is an address, then every 6 hours.
func (w *watcher) network() {
	if w.now().Before(w.netAt) {
		return
	}
	w.busy(true)
	defer w.busy(false)
	next := mendAgain
	if w.net() {
		next = netEvery
	}
	w.netAt = w.now().Add(next)
}

func (w *watcher) needed(now uint64) bool {
	since := w.now().Sub(w.ran)
	switch {
	case w.ran.IsZero() || since >= mendAnyway || since < 0:
		return true
	case !w.settled || exists(filepath.Join(w.run, "afterparty-quiet", "until")) || w.onTrial() || w.filterUnknown():
		return now != w.seen || since >= mendAgain
	}
	return now != w.seen
}

// onTrial: limited firewall sources wait for their confirmation, and are taken back when the time is up.
func (w *watcher) onTrial() bool {
	first, _, _ := strings.Cut(readWord(filepath.Join(w.run, "afterparty", "fw-trial")), "\n")
	return first != "" && first != "reverted"
}

// filterUnknown: the firewall is on, but the kernel does not tell whether it is still in place: look with iptables.
func (w *watcher) filterUnknown() bool {
	_, err := w.filter()
	return err != nil && exists(filepath.Join(w.run, "afterparty-fw.rules"))
}

func (w *watcher) runHook(mode string) bool {
	// Going back to an older version puts its hook.sh here before it stops us. That one may not know the mode and would
	// start as a second hook. It can also be swapped after this check, so sh gets the file that was checked (as fd 3).
	script, err := os.Open(filepath.Join(w.dir, "hook.sh"))
	if err != nil {
		return false
	}
	defer script.Close()
	if b, err := io.ReadAll(script); err != nil || !bytes.Contains(b, []byte(mode+")")) {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), w.limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "/proc/self/fd/3", mode)
	cmd.ExtraFiles = []*os.File{script}
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM, Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) } // with the program that hangs
	err = cmd.Run()
	if ctx.Err() == nil {
		w.timeouts[mode] = 0
		return err == nil
	}
	w.timeouts[mode]++
	w.logf("keeper: hook.sh %s took over %.0f minutes - stopped", mode, w.limit.Minutes())
	// What comes after the hanging step never runs. The hook does these steps itself before it starts keeper again; if they
	// hang there too, the hardware watchdog restarts the speaker. After an update once is enough: it counts against it.
	if w.timeouts[mode] >= 3 || exists(filepath.Join(w.dir, "update-pending")) {
		w.giveUp()
	}
	return false
}

// Files whose owner, rights, size or time matter; folders only by owner and rights, their time changes with every file.
func (w *watcher) paths() []string {
	in := func(base string, names ...string) (out []string) {
		for _, n := range names {
			out = append(out, filepath.Join(base, n))
		}
		return out
	}
	data := w.root + "/data"
	p := in(w.dir, "", "config", "hook.sh", "target.sh", "authorized_keys", "disable-adb", "adb-install", "sounds", "output.conf",
		"ports.local", "ports.afterpartyd", "firewall-from.confirmed")
	p = append(p, in(w.run, "afterparty", "afterparty/owners-checked", "afterparty/sysctl.orig", "afterparty/no-sshd",
		"afterparty/no-factory-reset", "afterparty/logged", "afterparty/fw-trial", "afterparty-update.lock", "afterparty-bt-blocked", "afterparty-quiet",
		"afterparty-fw.rules", "afterparty-watchdog.renew")...)
	p = append(p, data+"/.") // the folder itself: /data is a link on the Invoke (Join would drop the dot)
	p = append(p, in(data, "", "misc", "crash", "misc/bluedroid", "misc/dns", "dnsmasq.conf", "dnsmasq-resolv.conf", "dnsmasq-hosts",
		"afterparty-dns", "afterparty-dns/dnsmasq-resolv.conf", "afterparty-dns/dnsmasq-hosts")...)
	p = append(p, in(w.root+"/home/root", "", ".ssh", ".ssh/authorized_keys")...)
	for _, g := range []string{filepath.Join(w.dir, "sounds", "*"), filepath.Join(w.dir, "*.bak"), filepath.Join(w.dir, "services", "*"),
		filepath.Join(w.dir, "bin", "*"),
		w.root + "/dev/snd/pcmC*D*c"} { // microphones, also one plugged in later: for root only
		m, _ := filepath.Glob(g)
		p = append(p, m...)
	}
	return p
}

// Small files whose content matters: settings (saved twice within one tick of the clock, time and size can be the same),
// mounts, kernel settings, radio switches.
func (w *watcher) contents() []string {
	p := []string{filepath.Join(w.dir, "config"), w.root + "/proc/mounts"}
	sys := w.root + "/proc/sys/"
	for _, k := range []string{"net/ipv4/icmp_echo_ignore_broadcasts", "net/ipv4/icmp_ignore_bogus_error_responses", "net/ipv4/tcp_challenge_ack_limit",
		"net/ipv4/tcp_sack", "kernel/kptr_restrict", "kernel/dmesg_restrict", "kernel/sysrq", "fs/protected_symlinks", "fs/protected_hardlinks"} {
		p = append(p, sys+k)
	}
	for _, g := range []string{sys + "net/ipv4/conf/*/*_redirects", sys + "net/ipv6/conf/*/disable_ipv6", w.root + "/sys/class/rfkill/rfkill*/type",
		w.root + "/sys/class/rfkill/rfkill*/soft"} {
		m, _ := filepath.Glob(g)
		p = append(p, m...)
	}
	return p
}

func (w *watcher) fingerprint() uint64 {
	h := fnv.New64a()
	for _, p := range w.paths() {
		describe(h, p)
	}
	for _, p := range w.contents() {
		b, err := os.ReadFile(p)
		fmt.Fprintf(h, "%s %v %q\n", p, err == nil, b)
	}
	filter, _ := w.filter()
	fmt.Fprintln(h, w.logins(), filter, w.feeder(), w.foreign(), w.longLogs())
	return h.Sum64()
}

func describe(h io.Writer, p string) {
	fi, err := os.Lstat(p)
	if err != nil {
		fmt.Fprintln(h, p, "missing")
		return
	}
	st, _ := fi.Sys().(*syscall.Stat_t)
	fmt.Fprintln(h, p, fi.Mode(), st.Uid, st.Gid, st.Ino)
	if !fi.IsDir() {
		fmt.Fprintln(h, fi.Size(), st.Nlink, fi.ModTime().UnixNano(), st.Ctim)
	}
}

// feeder: does the hardware watchdog's feeder run?
func (w *watcher) feeder() bool {
	pid := readWord(filepath.Join(w.run, "afterparty-watchdog.pid"))
	return pid != "" && exists(filepath.Join(w.root, "/proc", pid))
}

// foreign: what another program put under our names in /run; run_guard moves it aside.
func (w *watcher) foreign() (names []string) {
	all, _ := filepath.Glob(filepath.Join(w.run, "afterparty-*"))
	for _, p := range all {
		fi, err := os.Lstat(p)
		if err != nil {
			continue
		}
		if st, ok := fi.Sys().(*syscall.Stat_t); fi.Mode()&os.ModeSymlink != 0 || ok && int(st.Uid) != os.Geteuid() {
			names = append(names, fi.Name())
		}
	}
	return names
}

func (w *watcher) longLogs() (names []string) {
	all, _ := filepath.Glob(filepath.Join(w.dir, "log", "*.log"))
	for _, p := range append(all, filepath.Join(w.dir, "hook.log")) {
		if fi, err := os.Stat(p); err == nil && fi.Size() > logLimit {
			names = append(names, p)
		}
	}
	return names
}

// logins: which ways in are open right now: our own SSH server, Harman's, adb. Sessions come and go and do not count.
func (w *watcher) logins() string {
	own := filepath.Join(w.dir, "dropbearmulti")
	pid := readWord(filepath.Join(w.run, "afterparty-dropbear.pid"))
	var ours, vendor, adb bool
	dirs, _ := filepath.Glob(w.root + "/proc/[0-9]*")
	for _, d := range dirs {
		b, err := os.ReadFile(filepath.Join(d, "cmdline"))
		if err != nil || len(b) == 0 {
			continue
		}
		args := strings.Split(string(b), "\x00")
		switch name := filepath.Base(args[0]); {
		case args[0] == own:
			ours = ours || filepath.Base(d) == pid
		case strings.HasPrefix(name, "dropbear") || name == "logwrapper" && len(args) > 1 && strings.HasPrefix(filepath.Base(args[1]), "dropbear"):
			vendor = true
		case name == "adbd":
			adb = true
		}
	}
	return fmt.Sprint("pid ", pid, " ours ", ours, " vendor ", vendor, " adb ", adb)
}
