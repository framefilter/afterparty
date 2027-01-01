package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestKernelLog(t *testing.T) {
	now := time.Date(2026, 12, 31, 10, 24, 0, 0, time.UTC)
	k := newKernLog()
	k.file, k.now = filepath.Join(t.TempDir(), "kernel.log"), func() time.Time { return now }
	read := func() string { b, _ := os.ReadFile(k.file); return string(b) }
	for _, chatter := range []string{"4,1,18246900068,-;Libresnd  snd_open\n", "4,2,18246900068,-;ADDBA RSP: Failed(02:00:00:00:00:01 tid=6)\n",
		"4,3,18246900068,-;BERLIN_DEBUGFS: rec buf full\n", "14,5,1,-;init: waitpid returned pid 2083, status = 00000000\n", "4,6,1,-;arun: mgmt.c - init_hdev\n", "4,4,1,-;\n", "broken"} {
		k.record(chatter)
	}
	if read() != "" {
		t.Fatal("chatter written: " + read())
	}
	k.record("4,39831,18246900068,-;INFO: task mmcqd:77 blocked for more than 120 seconds.\n SUBSYSTEM=x\n")
	k.record("4,39832,18247900068,-;INFO: task mmcqd:78 blocked for more than 120 seconds.\n")
	want := "2026/12/31 10:24:00 INFO: task mmcqd:77 blocked for more than 120 seconds. (up 18246 s)\n"
	if read() != want {
		t.Fatalf("%q", read())
	}
	now = now.Add(kernPeriod)
	k.record("4,39833,18847900068,-;INFO: task mmcqd:79 blocked for more than 120 seconds.\n")
	if n := strings.Count(read(), "\n"); n != 2 {
		t.Fatalf("again after ten minutes: %d lines", n)
	}
	now = now.Add(time.Hour)
	for i := range 600 {
		k.record(fmt.Sprintf("3,%d,1,-;problem %c%c\n", i, 'a'+i%26, 'a'+i/26))
	}
	if n := strings.Count(read(), "problem"); n != kernLines {
		t.Fatalf("flood: %d lines", n)
	}
	if n := strings.Count(read(), "too many messages"); n != 1 {
		t.Fatalf("flood: said %d times", n)
	}
	now = now.Add(time.Hour)
	k.record(`4,1,1,-;joined M\xc3\xbcller\x0a` + "\n")
	if !strings.HasSuffix(read(), "joined Müller\\x0a\n") {
		t.Fatalf("letters: %q", read())
	}
}

// What the kernel said while afterpartyd was down is written at its next start, older messages are not.
func TestKernelLogRestart(t *testing.T) {
	dir := t.TempDir()
	run := func(old, live []string) string {
		k := newKernLog()
		k.file, k.mark = filepath.Join(dir, "kernel.log"), filepath.Join(dir, "seen")
		os.Remove(k.file)
		waiting := false
		k.follow(func(b []byte) (int, error) {
			from := &old
			if waiting {
				from = &live
			}
			if len(*from) == 0 && !waiting {
				return 0, syscall.EAGAIN
			}
			if len(*from) == 0 {
				return 0, syscall.EIO
			}
			n := copy(b, (*from)[0])
			*from = (*from)[1:]
			return n, nil
		}, func() error { waiting = true; return nil })
		b, _ := os.ReadFile(k.file)
		return string(b)
	}
	a, b, c, d := "4,8,1,-;from the start\n", "4,9,1,-;while running\n", "3,10,1,-;Killed process x\n", "4,11,1,-;after that\n"
	if got := run([]string{a}, []string{b}); strings.Contains(got, "from the start") || !strings.Contains(got, "while running") {
		t.Fatalf("first start: %q", got)
	}
	got := run([]string{a, b, c}, []string{d})
	if strings.Contains(got, "start") || strings.Contains(got, "running") || !strings.Contains(got, "Killed process") || !strings.Contains(got, "after that") {
		t.Fatalf("next start: %q", got)
	}
}

// A pipe somebody put in the place of the mark must not hold up the log.
func TestKernelLogMarkPipe(t *testing.T) {
	k := newKernLog()
	k.mark = filepath.Join(t.TempDir(), "seen")
	if err := syscall.Mkfifo(k.mark, 0o600); err != nil {
		t.Skip(err)
	}
	done := make(chan bool)
	go func() { k.loadMark(); k.saveMark(1); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("hangs")
	}
}

// Home Assistant takes only warnings and errors by default: what is in the kernel's log is at least a warning.
func TestKernelLogLevel(t *testing.T) {
	for _, c := range []struct {
		service, text string
		want          uint32
	}{
		{kernelService, "wlan0: firmware restarted", espLogWarn},
		{kernelService, "ERROR in driver", espLogError},
		{"afterpartyd", "Bus on /run/x", espLogInfo},
	} {
		if got := espLineLevel(c.service, c.text); got != c.want {
			t.Errorf("%s %q: %d", c.service, c.text, got)
		}
	}
	if m := syslogMessage("", logLine{Service: kernelService, Text: "wlan0: firmware restarted"}); !strings.HasPrefix(m, "<132>") {
		t.Error("syslog: " + m)
	}
}
