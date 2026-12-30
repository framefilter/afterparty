package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
)

// "-run-as <uid> <programm> ...": nur eine Nummer über 0 und ein Programm; nie root, nie ohne Programm.
func TestRunAsArgs(t *testing.T) {
	uid, prog, err := parseRunAs([]string{"afterpartyd", "-run-as", "10952", "sendspin-cli", "--name", "Lautsprecher"})
	if err != nil || uid != 10952 || !slices.Equal(prog, []string{"sendspin-cli", "--name", "Lautsprecher"}) {
		t.Fatalf("gültig: %d %v %v", uid, prog, err)
	}
	for _, bad := range [][]string{
		{"afterpartyd", "-run-as", "0", "sh"},
		{"afterpartyd", "-run-as", "-5", "sh"},
		{"afterpartyd", "-run-as", "10952"},
		{"afterpartyd", "-run-as", "x", "sh"},
		{"afterpartyd", "-run-as", "99999999999", "sh"},
	} {
		if _, _, err := parseRunAs(bad); err == nil {
			t.Errorf("angenommen: %v", bad)
		}
	}
}

// The player's state file is only taken over if it is a plain file as the player writes it: that user may be taken over.
func TestStateFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "state")
	good := "# Written by sendspin-cli. Edits are overwritten.\nblob-rec_0 = AAEC/+=\nname = K\u00fcche = 1\nempty = \nmuted = false\n"
	for in, ok := range map[string]bool{good: true, "": false, "a = b": false, "junk\n": false, "a = b\x00\n": false,
		"a = \x1b[1m\n": false, "a = \xff\n": false, "a = " + strings.Repeat("x", 65<<10) + "\n": false} {
		os.WriteFile(p, []byte(in), 0o600)
		if b, err := stateFile(p); (err == nil) != ok || ok && string(b) != in {
			t.Errorf("%.40q: %v", in, err)
		}
	}
	os.WriteFile(p, []byte(good), 0o600)
	if err := os.Symlink(p, p+".link"); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(p+".fifo", 0o600); err != nil { // must not wait for a writer
		t.Fatal(err)
	}
	for _, bad := range []string{p + ".link", p + ".fifo", filepath.Dir(p), p + ".none"} {
		if _, err := stateFile(bad); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
}
