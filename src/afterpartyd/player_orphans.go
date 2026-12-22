package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
)

// Wiedergabe-Prozesse (gst-launch, aplay) überleben keinen Neustart von afterpartyd: sonst spielte ein Radio weiter,
// das weder der Lautsprecher noch Home Assistant mehr anhalten kann (die neue Laufzeit kennt es nicht).
// - childProc: eigene Prozessgruppe und SIGTERM, sobald afterpartyd endet (Pdeathsig, auch bei einem Absturz).
// - trackPlayer/untrackPlayer: "<PID> <Startzeit>" je laufender Wiedergabe in $AFTERPARTY_RUN/afterparty/players.
// - sweepPlayers beim Start: beendet, was dort noch steht und noch derselbe Prozess ist (Startzeit aus /proc), dann
//   ist die Liste leer. Eine inzwischen anders vergebene PID bleibt unberührt.

var playersMu sync.Mutex

func playersFile() string { return filepath.Join(runDir, "afterparty", "players") }

func childProc(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
	cmd.SysProcAttr.Pdeathsig = syscall.SIGTERM
}

// procStart: Startzeit des Prozesses (Feld 22 von /proc/<pid>/stat, Takte seit dem Systemstart); "" = gibt es nicht
func procStart(pid int) string {
	b, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat"))
	if err != nil {
		return ""
	}
	s := string(b)
	f := strings.Fields(s[strings.LastIndexByte(s, ')')+1:])
	if len(f) < 20 {
		return ""
	}
	return f[19]
}

func readPlayers() []string {
	b, err := os.ReadFile(playersFile())
	if err != nil {
		return nil
	}
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

func writePlayers(lines []string) {
	if len(lines) == 0 {
		os.Remove(playersFile())
		return
	}
	writePrivate(playersFile(), []byte(strings.Join(lines, "\n")+"\n"))
}

func trackPlayer(cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	pid := cmd.Process.Pid
	playersMu.Lock()
	defer playersMu.Unlock()
	writePlayers(append(readPlayers(), fmt.Sprintf("%d %s", pid, procStart(pid))))
}

func untrackPlayer(cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	pre := strconv.Itoa(cmd.Process.Pid) + " "
	playersMu.Lock()
	defer playersMu.Unlock()
	var keep []string
	for _, l := range readPlayers() {
		if l != "" && !strings.HasPrefix(l, pre) {
			keep = append(keep, l)
		}
	}
	writePlayers(keep)
}

// sweepPlayers: beim Start, bevor eine eigene Wiedergabe beginnt
func sweepPlayers() {
	playersMu.Lock()
	defer playersMu.Unlock()
	for _, l := range readPlayers() {
		f := strings.Fields(l)
		if len(f) != 2 {
			continue
		}
		pid, err := strconv.Atoi(f[0])
		if err != nil || pid <= 1 || procStart(pid) != f[1] {
			continue
		}
		syscall.Kill(-pid, syscall.SIGTERM)
		logf("Playback of the previous run stopped (pid %d)", pid)
	}
	os.Remove(playersFile())
}
