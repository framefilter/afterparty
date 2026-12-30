package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"syscall"
	"unicode/utf8"
)

// "afterpartyd -run-as <uid> <programm> [argumente]": Rechte abgeben und das Programm unter derselben PID starten
// (Hook und Quellenerkennung sehen das Programm selbst). Für Dienste, die Daten aus dem Netz auswerten (sendspin-cli):
// eigene Gruppe gleicher Nummer, keine Zusatzgruppen, keine Capabilities, kein Rückweg zu mehr Rechten (no_new_privs).
// Das Gerät hat weder su noch chpst; die Dienstskripte nutzen deshalb dieses Programm.

// asUser: calls that give up root first; -run-as only comes back with an error
var asUser = map[string]func(args []string) error{"-run-as": runAs, "-read-state": readState}

func asUserCall(args []string) int {
	if err := asUser[args[1]](args); err != nil {
		fmt.Fprintln(os.Stderr, "afterpartyd "+args[1]+":", err)
		return 1
	}
	return 0
}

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
	if err := dropTo(uid); err != nil {
		return err
	}
	return syscall.Exec(path, prog, os.Environ())
}

// dropTo gives up root for good: this user, its own group, no others.
func dropTo(uid int) error {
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
	return syscall.Setuid(uid)
}

// "afterpartyd -read-state <uid> <file>": sendspin-cli's state file to stdout, read as the user who owns it
// (services/sendspin.sh keeps a copy for the starts as root). That user may have been taken over: no links, nothing that
// blocks (a FIFO), and only what the player writes itself, lines of "name = value".
func readState(args []string) error {
	uid, rest, err := parseRunAs(args)
	if err != nil {
		return err
	}
	if err := dropTo(uid); err != nil {
		return err
	}
	b, err := stateFile(rest[0])
	if err != nil {
		return err
	}
	_, err = os.Stdout.Write(b)
	return err
}

var stateLines = regexp.MustCompile(`^(?:(?:#[^\pC]*|[^\pC\s=]{1,256} = [^\pC]*)?\n)+$`)

func stateFile(path string) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return nil, errors.New("state: not a file")
	}
	const max = 64 << 10
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, err
	}
	if len(b) > max || !utf8.Valid(b) || !stateLines.Match(b) {
		return nil, errors.New("state: not as the player writes it")
	}
	return b, nil
}
