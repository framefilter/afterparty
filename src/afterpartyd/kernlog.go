package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Messages of the Linux kernel in the speaker's own logs (log/kernel.log), and so in the diagnostics package, the syslog and
// Home Assistant's log. After a crash the kernel restarts the speaker within a second and keeps nothing; what it said before
// is then the only trace. Each line is on the flash before the next one is read, so only what is out of the ordinary goes
// there: no chatter of the vendor's drivers, the same message once in ten minutes, a limited number in that time (enough for
// several long reports: what matters most can be their last line).

const (
	kernelService = "kernel"
	kernLines     = 300 // in one kernPeriod
	kernPeriod    = 10 * time.Minute
	kernKinds     = 400 // different messages remembered, more than kernLines
	kernLine      = 500
)

var (
	// what a healthy speaker says: sound opened, Wi-Fi block acknowledgment refused, vendor's debug buffer, a program ended, Bluetooth set up
	kernChatter = regexp.MustCompile(`^(?:Libresnd\b|ADDBA RSP: Failed|BERLIN_DEBUGFS: rec buf full|init: (?:waitpid returned|untracked) pid|arun: |hci_setup_link_policy|RSSI dropped|Selected Antenna)`)
	kernNumbers = regexp.MustCompile(`0x[0-9a-fA-F]+|\b[0-9a-fA-F]{8,}\b|\d+`)
	kernEscape  = regexp.MustCompile(`\\x[89a-f][0-9a-f]`) // the kernel's way to write letters beyond ASCII; control characters stay escaped
)

type kernLog struct {
	file   string
	mark   string // number of the last message read, gone after a restart of the speaker like the kernel's messages
	now    func() time.Time
	seen   map[string]time.Time // message without its numbers -> last written
	period time.Time
	lines  int
}

func newKernLog() *kernLog {
	return &kernLog{file: filepath.Join(logDir, kernelService+".log"), mark: filepath.Join(runDir, "afterparty-kernel.seen"),
		now: time.Now, seen: map[string]time.Time{}}
}

// Run reads /dev/kmsg. Every reader has its own position there, so nothing is taken from anybody.
func (k *kernLog) Run() {
	fd, err := syscall.Open("/dev/kmsg", syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NONBLOCK, 0)
	if err != nil {
		logf("Kernel messages: %v", err)
		return
	}
	defer syscall.Close(fd)
	k.follow(func(b []byte) (int, error) { return syscall.Read(fd, b) }, func() error { return syscall.SetNonblock(fd, false) })
}

// follow: first what is there already. Of that, only what came while afterpartyd was down is new (it may be the reason);
// at its first start nothing is. Then (wait) every message as it comes.
func (k *kernLog) follow(read func([]byte) (int, error), wait func() error) {
	last, again := k.loadMark()
	live := false
	buf := make([]byte, 8<<10)
	for {
		n, err := read(buf)
		switch {
		case err == syscall.EINTR || err == syscall.EPIPE: // EPIPE: overwritten before we came; the next read goes on
			continue
		case err == syscall.EAGAIN && !live:
			live = true
			k.saveMark(last)
			err = wait()
		case err == nil && n > 0:
			last = k.take(string(buf[:n]), last, live, again)
		case err == nil:
			err = io.EOF
		}
		if err != nil {
			logf("Kernel messages: reading ended (%v)", err)
			return
		}
	}
}

// take handles one record; the result is the number of the last one read.
func (k *kernLog) take(rec string, last uint64, live, again bool) uint64 {
	seq, ok := kernSeq(rec)
	if !ok || !live && seq <= last {
		return last
	}
	if live || again {
		k.record(rec)
	}
	if live {
		k.saveMark(seq)
	}
	return seq
}

func kernSeq(rec string) (uint64, bool) {
	head, _, _ := strings.Cut(rec, ";")
	f := strings.Split(head, ",")
	if len(f) < 3 {
		return 0, false
	}
	n, err := strconv.ParseUint(f[1], 10, 64)
	return n, err == nil
}

// loadMark: only a file of our own counts, others may write in the folder.
func (k *kernLog) loadMark() (uint64, bool) {
	st, err := os.Lstat(k.mark)
	if err != nil || !st.Mode().IsRegular() {
		return 0, false
	}
	if sys, ok := st.Sys().(*syscall.Stat_t); !ok || int(sys.Uid) != os.Getuid() {
		os.Remove(k.mark)
		return 0, false
	}
	b, _ := os.ReadFile(k.mark)
	n, err := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
	return n, err == nil
}

func (k *kernLog) saveMark(n uint64) {
	f, err := os.OpenFile(k.mark, os.O_CREATE|os.O_WRONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0o600) // a pipe there must not hold us up
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%020d\n", n) // always the same length: never half a number
}

// record: one record, "level,number,microseconds,flags;text" and lines with details that begin with a space.
func (k *kernLog) record(rec string) {
	head, text, ok := strings.Cut(rec, ";")
	if !ok {
		return
	}
	text, _, _ = strings.Cut(text, "\n")
	text = kernEscape.ReplaceAllStringFunc(text, func(e string) string {
		b, _ := strconv.ParseUint(e[2:], 16, 8)
		return string([]byte{byte(b)})
	})
	if !k.wanted(text) {
		return
	}
	at := ""
	if f := strings.Split(head, ","); len(f) > 2 && len(f[2]) > 6 {
		at = " (up " + f[2][:len(f[2])-6] + " s)"
	}
	if len(text) > kernLine {
		text = text[:kernLine] + "..."
	}
	k.write(text + at)
	if k.lines == kernLines {
		k.write("too many messages, more are left out for up to ten minutes")
	}
}

func (k *kernLog) write(line string) {
	f, err := os.OpenFile(k.file, os.O_CREATE|os.O_APPEND|os.O_WRONLY|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	f.WriteString(k.now().Format("2006/01/02 15:04:05 ") + line + "\n")
	f.Sync()
}

func (k *kernLog) wanted(text string) bool {
	if strings.TrimSpace(text) == "" || kernChatter.MatchString(text) {
		return false
	}
	now := k.now()
	kind := kernNumbers.ReplaceAllString(text, "#")
	if t, ok := k.seen[kind]; ok && now.Sub(t) < kernPeriod && !now.Before(t) {
		return false
	}
	if now.Sub(k.period) >= kernPeriod || now.Before(k.period) {
		k.period, k.lines = now, 0
	}
	if k.lines >= kernLines {
		return false
	}
	if len(k.seen) >= kernKinds {
		clear(k.seen)
	}
	k.lines++
	k.seen[kind] = now
	return true
}
