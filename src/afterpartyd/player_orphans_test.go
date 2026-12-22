package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// C7: ein Wiedergabe-Prozess überlebt keinen Neustart von afterpartyd. Er stirbt mit afterpartyd (Pdeathsig), und
// was davon übrig ist (z. B. nach einem Absturz vor dem Setzen), beendet der nächste Start (sweepPlayers).

func alive(pid int) bool {
	b, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat"))
	if err != nil {
		return false
	}
	s := string(b)
	f := strings.Fields(s[strings.LastIndexByte(s, ')')+1:])
	return len(f) > 0 && f[0] != "Z"
}

func waitGone(pid int) bool {
	for i := 0; i < 50; i++ {
		if !alive(pid) {
			return true
		}
		time.Sleep(100 * time.Millisecond)
	}
	return false
}

func TestSweepKillsPreviousPlayers(t *testing.T) {
	oldRun := runDir
	runDir = t.TempDir()
	t.Cleanup(func() { runDir = oldRun })
	os.MkdirAll(filepath.Join(runDir, "afterparty"), 0o700)
	cmd := exec.Command("sleep", "30")
	childProc(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go cmd.Wait()
	trackPlayer(cmd)
	other := exec.Command("sleep", "30") // gleiche PID-Zeile, aber anderer Startzeitpunkt: ein fremder Prozess
	other.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	other.Start()
	go other.Wait()
	defer syscall.Kill(-other.Process.Pid, syscall.SIGKILL)
	f, _ := os.OpenFile(playersFile(), os.O_APPEND|os.O_WRONLY, 0o600)
	f.WriteString(strconv.Itoa(other.Process.Pid) + " 1\n")
	f.Close()
	sweepPlayers()
	if !waitGone(cmd.Process.Pid) {
		t.Fatal("Wiedergabe der vorigen Laufzeit läuft weiter")
	}
	if !alive(other.Process.Pid) {
		t.Fatal("fremden Prozess mit wiederverwendeter PID beendet")
	}
	if _, err := os.Stat(playersFile()); err == nil {
		t.Fatal("Liste nicht entfernt")
	}
}

func TestPlayerDiesWithDaemon(t *testing.T) {
	if os.Getenv("AP_ORPHAN_PARENT") == "1" {
		cmd := exec.Command("sleep", "30")
		childProc(cmd)
		cmd.Start()
		os.Stdout.WriteString(strconv.Itoa(cmd.Process.Pid) + "\n")
		os.Exit(0) // wie ein beendetes afterpartyd: ohne Aufräumen
	}
	c := exec.Command(os.Args[0], "-test.run=^TestPlayerDiesWithDaemon$")
	c.Env = append(os.Environ(), "AP_ORPHAN_PARENT=1")
	out, err := c.Output()
	if err != nil && len(out) == 0 {
		t.Fatal(err)
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(out)))
	if pid == 0 {
		t.Fatalf("keine PID: %q", out)
	}
	if !waitGone(pid) {
		syscall.Kill(-pid, syscall.SIGKILL)
		t.Fatal("Wiedergabe überlebt das Ende von afterpartyd")
	}
}
