package main

import (
	"slices"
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
