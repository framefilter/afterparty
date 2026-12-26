package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"syscall"
	"time"
)

// "afterpartyd -own-host <programm> [argumente]": wartet auf eine Adresse im WLAN und startet das Programm dann unter
// derselben PID mit einem eigenen Rechnernamen. librespot und shairport-sync kündigen sich unter dem Namen des Systems
// an; der heißt auf jedem Invoke "podium", und mit zwei Lautsprechern spielte ein Handy auf dem falschen. Ihre Adresse
// suchen sie nur beim Start. Der Name gilt nur für dieses Programm (eigener UTS-Namensraum), nicht für Harmans Software.
func startNamed(args []string, mac string, every time.Duration, ips func() []string, start func(host string, prog []string) error) error {
	if len(args) < 3 {
		return errors.New("usage: afterpartyd -own-host <program> [args]")
	}
	for len(ips()) == 0 {
		time.Sleep(every)
	}
	return start(announceHost(mac), args[2:])
}

// waitStart: Aufrufe, die ein Programm erst mit einer Adresse im WLAN starten; "-on-wifi" ändert den Rechnernamen nicht
// (Sendspin: Music Assistant soll keinen neuen Player sehen).
var waitStart = map[string]func(host string, prog []string) error{"-own-host": execAs, "-on-wifi": execPlain}

// execAs kehrt nur bei einem Fehler zurück. Geht der eigene Name nicht (Kernel ohne Namensräume), startet das Programm
// trotzdem, mit dem Namen des Systems.
func execAs(host string, prog []string) error {
	path, err := exec.LookPath(prog[0])
	if err != nil {
		return err
	}
	runtime.LockOSThread() // Namensraum und Exec im selben Thread
	if err := syscall.Unshare(syscall.CLONE_NEWUTS); err != nil {
		fmt.Fprintf(os.Stderr, "afterpartyd -own-host: %v, using the system's host name\n", err)
	} else if err := syscall.Sethostname([]byte(host)); err != nil {
		fmt.Fprintf(os.Stderr, "afterpartyd -own-host: %v, using the system's host name\n", err)
	}
	return syscall.Exec(path, prog, os.Environ())
}

// execPlain: dasselbe mit dem Namen des Systems.
func execPlain(_ string, prog []string) error {
	path, err := exec.LookPath(prog[0])
	if err != nil {
		return err
	}
	return syscall.Exec(path, prog, os.Environ())
}
