package main

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// Sperre der Updates, dieselbe wie in apply-update.sh: ein Verzeichnis in /run mit der Prozessnummer des Halters.
// afterpartyd nimmt sie vor dem Auspacken (Weboberfläche, Upload, -update-file) und übergibt sie apply-update.sh
// (AFTERPARTY_UPDATE_LOCK=held), das sie am Ende freigibt. Eine Sperre ohne lebenden Prozess ist verwaist.
func updateLockDir() string { return filepath.Join(runDir, "afterparty-update.lock") }

func errUpdateRunning() error {
	return uiErrorf("update already running", "Update läuft bereits")
}

// foreignUpdateLock: something in the lock's place that is not a folder of our own. In /run any program can make one, and
// it would block every update.
func foreignUpdateLock() bool {
	fi, err := os.Lstat(updateLockDir())
	if err != nil {
		return false
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	return !fi.IsDir() || !ok || int(st.Uid) != os.Geteuid()
}

// clearUpdateLock takes an abandoned lock away. One that is not ours is moved aside, not deleted: its owner could still
// change what is in it.
func clearUpdateLock() {
	if !foreignUpdateLock() {
		os.RemoveAll(updateLockDir())
		return
	}
	if aside, err := os.MkdirTemp(runDir, ".afterparty-refused."); err == nil {
		os.Rename(updateLockDir(), filepath.Join(aside, "afterparty-update.lock"))
	}
}

// updateLockHolder: Prozessnummer des Halters, 0 = frei oder verwaist.
func updateLockHolder() int {
	if foreignUpdateLock() {
		return 0
	}
	b, err := os.ReadFile(filepath.Join(updateLockDir(), "pid"))
	if err != nil {
		if _, serr := os.Lstat(updateLockDir()); serr == nil {
			return -1 // eben angelegt, Nummer noch nicht geschrieben: belegt
		}
		return 0
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || pid <= 0 {
		return -1
	}
	if err := syscall.Kill(pid, 0); err != nil && !errors.Is(err, syscall.EPERM) {
		return 0
	}
	return pid
}

// acquireUpdateLock: Sperre für diesen Prozess; Fehler "läuft bereits", wenn ein lebender Prozess sie hält.
func acquireUpdateLock() error {
	dir := updateLockDir()
	for range 2 {
		if err := os.Mkdir(dir, 0o700); err == nil {
			return os.WriteFile(filepath.Join(dir, "pid"), []byte(strconv.Itoa(os.Getpid())+"\n"), 0o600)
		} else if !errors.Is(err, os.ErrExist) {
			return err
		}
		if updateLockHolder() != 0 {
			return errUpdateRunning()
		}
		clearUpdateLock() // verwaist
	}
	return errUpdateRunning()
}

// releaseUpdateLock gibt die Sperre frei, wenn dieser Prozess sie hält.
func releaseUpdateLock() {
	if updateLockHolder() == os.Getpid() {
		os.RemoveAll(updateLockDir())
	}
}
