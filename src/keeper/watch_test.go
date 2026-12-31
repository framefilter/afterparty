package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

type room struct {
	*watcher
	t     *testing.T
	clock time.Time
	runs  int
	table string      // the packet filter; "" = the kernel does not tell
	does  func() bool // what a run of the steps does here
}

func newRoom(t *testing.T) *room {
	d := t.TempDir()
	r := &room{t: t, clock: time.Unix(1000, 0), does: func() bool { return true }}
	r.watcher = newWatcher(newKeeper(filepath.Join(d, "d"), filepath.Join(d, "r"), ""), d)
	r.table = "1"
	r.filter = func() (string, error) {
		if r.table == "" {
			return "", os.ErrPermission
		}
		return r.table, nil
	}
	r.now = func() time.Time { return r.clock }
	r.mend = func() bool { r.runs++; return r.does() }
	r.set("d/config", "SSH=\"on\"\n")
	r.set("proc/mounts", "tmpfs /home/root tmpfs rw 0 0\n")
	r.set("proc/sys/kernel/sysrq", "0\n")
	r.set("proc/sys/net/ipv6/conf/wlan0/disable_ipv6", "1\n")
	r.set("sys/class/rfkill/rfkill0/soft", "0\n")
	r.set("dev/snd/pcmC0D0c", "")
	r.set("r/afterparty-dropbear.pid", "50\n")
	r.program("50", r.path("d/dropbearmulti"), "dropbear", "-p", "22")
	r.look(0, 1, "the first look always runs the steps")
	return r
}

func (r *room) path(p string) string { return filepath.Join(r.root, p) }
func (r *room) set(p, text string) {
	r.t.Helper()
	os.MkdirAll(filepath.Dir(r.path(p)), 0o755)
	if err := os.WriteFile(r.path(p), []byte(text), 0o644); err != nil {
		r.t.Fatal(err)
	}
}
func (r *room) program(pid string, args ...string) {
	line := ""
	for _, a := range args {
		line += a + "\x00"
	}
	r.set("proc/"+pid+"/cmdline", line)
}

// look: after so many seconds, a look runs the steps this many times.
func (r *room) look(seconds, want int, what string) {
	r.t.Helper()
	r.clock = r.clock.Add(time.Duration(seconds) * time.Second)
	before := r.runs
	if r.round(); r.runs-before != want {
		r.t.Errorf("%s: %d runs, want %d", what, r.runs-before, want)
	}
}

func TestNothingChangedStartsNothing(t *testing.T) {
	r := newRoom(t)
	for i := 0; i < 50; i++ {
		r.look(10, 0, "nothing changed")
	}
	r.look(100, 1, "every 10 minutes anyway")
	r.look(10, 0, "and then quiet again")
}

func TestEveryChangeIsSeen(t *testing.T) {
	r := newRoom(t)
	for what, change := range map[string]func(){
		"settings":                 func() { r.set("d/config", "SSH=\"off\"\n") },
		"SSH keys":                 func() { r.set("d/authorized_keys", "ssh-ed25519 AAAA\n") },
		"adb switched off":         func() { r.set("d/disable-adb", "") },
		"a mount is gone":          func() { r.set("proc/mounts", "") },
		"kernel setting":           func() { r.set("proc/sys/kernel/sysrq", "1\n") },
		"IPv6 on":                  func() { r.set("proc/sys/net/ipv6/conf/wlan0/disable_ipv6", "0\n") },
		"new network interface":    func() { r.set("proc/sys/net/ipv6/conf/p2p0/disable_ipv6", "0\n") },
		"Bluetooth radio":          func() { r.set("sys/class/rfkill/rfkill0/soft", "1\n") },
		"name servers":             func() { r.set("data/dnsmasq-resolv.conf", "nameserver 10.0.0.1\n") },
		"folder open to everybody": func() { os.MkdirAll(r.path("data/misc"), 0o755); r.round(); os.Chmod(r.path("data/misc"), 0o777) },
		"replaced sound":           func() { r.set("d/sounds/start.wav", "RIFF") },
		"firewall rules removed":   func() { r.table = "2" },
		"own port opened":          func() { r.set("d/ports.local", "tcp 8080\n") },
		"service added":            func() { r.set("d/services/x.sh", "#!/bin/sh\n") },
		"program added":            func() { r.set("d/bin/x", "") },
		"watchdog feeder runs":     func() { r.set("proc/80/cmdline", "x"); r.set("r/afterparty-watchdog.pid", "80\n") },
		"watchdog feeder ended": func() {
			r.set("proc/80/cmdline", "x")
			r.set("r/afterparty-watchdog.pid", "80\n")
			r.round()
			os.RemoveAll(r.path("proc/80"))
		},
		"link under our name":          func() { os.Symlink("/nowhere", r.path("r/afterparty-svc-x.state")) },
		"log too long":                 func() { r.set("d/log/a.log", string(make([]byte, logLimit+1))) },
		"sound card plugged in":        func() { r.set("dev/snd/pcmC3D0c", "") },
		"microphone open to everybody": func() { os.Chmod(r.path("dev/snd/pcmC0D0c"), 0o666) },
		"adb runs":                     func() { r.program("60", "/sbin/adbd") },
		"vendor SSH runs":              func() { r.program("61", "/bin/logwrapper", "/usr/sbin/dropbear", "-B") },
		"own SSH ended":                func() { os.RemoveAll(r.path("proc/50")) },
	} {
		change()
		r.look(10, 1, what)
		r.look(10, 0, what+", afterwards")
	}
}

func TestDataBehindALink(t *testing.T) {
	r := newRoom(t)
	os.MkdirAll(r.path("lsync/data1"), 0o755)
	os.Symlink("lsync/data1", r.path("data"))
	r.look(10, 1, "link made")
	os.Chmod(r.path("lsync/data1"), 0o777)
	r.look(10, 1, "the folder behind it is open to everybody")
}

// The real run: an older hook.sh is not started, not even one that takes the place of the checked one while sh starts.
func TestOlderHookIsNeverRun(t *testing.T) {
	r := newRoom(t)
	r.set("d/hook.sh", "case $1 in --mend) echo > "+r.path("new")+" ;; esac\n")
	bin := r.path("bin")
	os.MkdirAll(bin, 0o755)
	os.WriteFile(filepath.Join(bin, "sh"), []byte("#!/bin/sh\nmv "+r.path("older")+" "+r.path("d/hook.sh")+"\nexec /bin/sh \"$@\"\n"), 0o755)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	r.set("older", "echo > "+r.path("second")+"\n")
	if !r.runHook("--mend") || !exists(r.path("new")) {
		t.Error("the checked script did not run")
	}
	if r.runHook("--mend") || exists(r.path("second")) {
		t.Error("an older hook.sh was started")
	}
}

func TestSessionsAndNewFilesDoNotCount(t *testing.T) {
	r := newRoom(t)
	r.program("70", r.path("d/dropbearmulti"), "dropbear", "-p", "22", "-2", "9")
	r.program("71", "sh", "-c", "pidof adbd dropbear")
	r.set("d/hook.log", "x\n")
	r.look(10, 0, "an SSH session, a shell, a new file in our folder")
}

func TestChangeDuringARun(t *testing.T) {
	r := newRoom(t)
	r.set("d/config", "A=1\n")
	r.does = func() bool {
		if r.runs == 2 { // somebody saves settings while the steps run
			r.set("d/config", "A=22\n")
		}
		return true
	}
	r.look(10, 2, "changed meanwhile: once more")
	r.look(10, 0, "then settled")
	r.does = func() bool { r.set("d/config", time.Now().String()); return true }
	r.look(600, 3, "always changing: no endless loop")
}

func TestNotSettledTriesAgain(t *testing.T) {
	r := newRoom(t)
	os.RemoveAll(r.path("proc/50"))
	r.does = func() bool { return false }
	r.look(10, 1, "own SSH down")
	r.look(10, 0, "pause")
	r.look(20, 1, "again after 30 seconds")
	r.set("d/config", "SSH=\"off\"\n")
	r.look(10, 1, "a changed setting does not wait")
	r.does = func() bool { return true }
	r.look(30, 1, "up again")
	r.look(30, 0, "settled")
	r.set("r/afterparty-quiet/until", "99\n")
	r.look(10, 1, "quiet start began")
	r.look(10, 0, "not at every look")
	r.look(20, 1, "but every 30 seconds, to end it in time")
}

func TestFirewallTrialAndUnknownFilter(t *testing.T) {
	r := newRoom(t)
	r.set("r/afterparty/fw-trial", "1000\n22 10.0.0.0/24\n")
	r.look(30, 1, "on trial: every 30 seconds, to take it back in time")
	r.look(30, 1, "still")
	r.set("r/afterparty/fw-trial", "reverted\n22 10.0.0.0/24\n")
	r.look(30, 1, "taken back")
	r.look(30, 0, "and then quiet")
	r.table = ""
	r.look(10, 1, "the kernel no longer tells")
	r.look(30, 0, "no firewall set: does not matter")
	r.set("r/afterparty-fw.rules", "-j DROP\n")
	r.look(10, 1, "firewall set")
	r.look(30, 1, "looks with iptables every 30 seconds")
}

func TestNetwork(t *testing.T) {
	r := newRoom(t)
	calls, up := 0, false
	r.net = func() bool { calls++; return up }
	for _, c := range []struct {
		wait, want int
		up         bool
	}{{0, 1, false}, {10, 1, false}, {20, 2, true}, {3600, 2, true}, {5 * 3600, 3, true}} {
		r.clock, up = r.clock.Add(time.Duration(c.wait)*time.Second), c.up
		if r.network(); calls != c.want {
			t.Errorf("after %d s: %d calls, want %d", c.wait, calls, c.want)
		}
	}
}

func TestStepThatAlwaysHangs(t *testing.T) {
	r := newRoom(t)
	r.set("d/hook.sh", "case $1 in --mend) sleep 60 ;; --net) exit 1 ;; esac\n")
	r.limit = 200 * time.Millisecond
	ends := 0
	r.giveUp = func() { ends++ }
	for i, want := range []int{0, 0, 1} {
		r.runHook("--net") // ends quickly, for want of a network: says nothing about the other
		if r.runHook("--mend"); ends != want {
			t.Errorf("run %d hung: gave up %d times, want %d", i+1, ends, want)
		}
	}
	r.timeouts["--mend"] = 0
	r.set("d/update-pending", "1\n")
	if r.runHook("--mend"); ends != 2 {
		t.Error("right after an update the first one is enough")
	}
}
