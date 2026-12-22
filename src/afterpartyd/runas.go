package main

import (
	"errors"
	"os"
	"os/exec"
	"strconv"
	"syscall"
)

// "afterpartyd -run-as <uid> <programm> [argumente]": Rechte abgeben und das Programm unter derselben PID starten
// (Hook und Quellenerkennung sehen das Programm selbst). Für Dienste, die Daten aus dem Netz auswerten (sendspin-cli):
// eigene Gruppe gleicher Nummer, keine Zusatzgruppen, keine Capabilities, kein Rückweg zu mehr Rechten (no_new_privs).
// Das Gerät hat weder su noch chpst; die Dienstskripte nutzen deshalb dieses Programm.

func parseRunAs(args []string) (int, []string, error) {
	if len(args) < 4 {
		return 0, nil, errors.New("usage: afterpartyd -run-as <uid> <program> [args]")
	}
	uid, err := strconv.Atoi(args[2])
	if err != nil || uid <= 0 || uid > 1<<31-2 {
		return 0, nil, errors.New("-run-as: uid must be a number above 0")
	}
	return uid, args[3:], nil
}

func runAs(args []string) error {
	uid, prog, err := parseRunAs(args)
	if err != nil {
		return err
	}
	path, err := exec.LookPath(prog[0])
	if err != nil {
		return err
	}
	const prSetNoNewPrivs = 38
	if _, _, e := syscall.RawSyscall(syscall.SYS_PRCTL, prSetNoNewPrivs, 1, 0); e != 0 {
		return e
	}
	if err := syscall.Setgroups([]int{}); err != nil {
		return err
	}
	if err := syscall.Setgid(uid); err != nil {
		return err
	}
	if err := syscall.Setuid(uid); err != nil {
		return err
	}
	return syscall.Exec(path, prog, os.Environ())
}
