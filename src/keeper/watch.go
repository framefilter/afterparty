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
)

// watcher runs the steps that keep the speaker as it should be (hook.sh --mend: SSH as set, Harman's own SSH, adb and
// factory reset off, protected folders, Bluetooth radio, IPv6 off, DNS copies, kernel settings, replaced sounds). The shell
// loop ran them every 30 seconds, about 60 processes each time, nearly always to find that nothing had changed.
//
// It knows nothing about how things should be, only what those steps look at: if all of that is as it was when they last
// ran through without changing anything, they would do nothing again.
type watcher struct {
	dir, run string
	root     string // "" on the speaker; a folder in tests
	mend     func() bool
	now      func() time.Time
	seen     uint64 // what everything looked like after the last run
	ran      time.Time
	settled  bool
	wake     chan bool
	busy     func(bool) // a round begins or goes on, or is over
	logf     func(string, ...any)
}

func newWatcher(k *keeper, root string) *watcher {
	w := &watcher{dir: k.dir, run: k.run, root: root, now: time.Now, wake: make(chan bool, 1), logf: k.logf}
	w.mend = w.runMend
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

func (w *watcher) needed(now uint64) bool {
	since := w.now().Sub(w.ran)
	switch {
	case w.ran.IsZero() || since >= mendAnyway || since < 0:
		return true
	case !w.settled || exists(filepath.Join(w.run, "afterparty-quiet", "until")):
		return now != w.seen || since >= mendAgain
	}
	return now != w.seen
}

func (w *watcher) runMend() bool {
	// Going back to an older version puts its hook.sh here before it stops us. That one does not know --mend and would
	// start as a second hook. It can also be swapped after this check, so sh gets the file that was checked (as fd 3).
	script, err := os.Open(filepath.Join(w.dir, "hook.sh"))
	if err != nil {
		return false
	}
	defer script.Close()
	if b, err := io.ReadAll(script); err != nil || !bytes.Contains(b, []byte("--mend)")) {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), mendLimit)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "/proc/self/fd/3", "--mend")
	cmd.ExtraFiles = []*os.File{script}
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM, Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) } // with the program that hangs
	err = cmd.Run()
	if ctx.Err() != nil {
		w.logf("keeper: the steps in hook.sh --mend took over %.0f minutes - stopped", mendLimit.Minutes())
	}
	return err == nil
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
	p := in(w.dir, "", "config", "hook.sh", "target.sh", "authorized_keys", "disable-adb", "adb-install", "sounds")
	p = append(p, in(w.run, "afterparty", "afterparty/owners-checked", "afterparty/sysctl.orig", "afterparty/no-sshd",
		"afterparty/no-factory-reset", "afterparty/logged", "afterparty-update.lock", "afterparty-bt-blocked", "afterparty-quiet")...)
	p = append(p, data+"/.") // the folder itself: /data is a link on the Invoke (Join would drop the dot)
	p = append(p, in(data, "", "misc", "crash", "misc/bluedroid", "misc/dns", "dnsmasq.conf", "dnsmasq-resolv.conf", "dnsmasq-hosts",
		"afterparty-dns", "afterparty-dns/dnsmasq-resolv.conf", "afterparty-dns/dnsmasq-hosts")...)
	p = append(p, in(w.root+"/home/root", "", ".ssh", ".ssh/authorized_keys")...)
	for _, g := range []string{filepath.Join(w.dir, "sounds", "*"), filepath.Join(w.dir, "*.bak")} {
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
	fmt.Fprintln(h, w.logins())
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
