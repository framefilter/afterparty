package main

import (
	"os"
	"strings"
	"testing"
)

// Der Tastenkanal gilt als geschützt nur mit der Kette im Eingang, verworfenen Ports aus dem Netz und der Regel, die
// auf dem Gerät nur root an den Router lässt; fehlt dem Kernel die Erweiterung owner, genügt der Schutz aus dem Netz.
func TestButtonGuardChecksTheFirewall(t *testing.T) {
	old := guardExec
	t.Cleanup(func() { guardExec = old })
	run := func(status func(args []string) int) error {
		guardExec = func(args ...string) int { return status(args) }
		return invokeButtonGuard()
	}
	joined := func(a []string) string { return strings.Join(a, " ") }
	if err := run(func([]string) int { return 0 }); err != nil {
		t.Fatalf("alles gesetzt: %v", err)
	}
	for name, c := range map[string]struct {
		match  string
		status int
		ok     bool
	}{
		"Firewall aus":         {"INPUT -j AFTERPARTY", 1, false},
		"9999 offen":           {"AFTERPARTY -p tcp --dport 9999 -j DROP", 1, false},
		"Regel fehlt":          {"--dport 9998 -m owner", 1, false},
		"iptables fehlt":       {"INPUT", -1, false},
		"ohne owner im Kernel": {"-m owner", 2, true},
	} {
		err := run(func(a []string) int {
			if strings.Contains(joined(a), c.match) {
				return c.status
			}
			return 0
		})
		if (err == nil) != c.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
	tries := 0
	if err := run(func([]string) int {
		if tries++; tries == 1 {
			return 4 // xtables-Sperre (der Hook setzt gerade Regeln)
		}
		return 0
	}); err != nil || tries < 2 {
		t.Fatalf("Sperre nicht wiederholt: %v", err)
	}
}

// Die Regel, die afterpartyd prüft, ist genau die, die target.sh setzt.
func TestWAMPGuardMatchesTarget(t *testing.T) {
	b, err := os.ReadFile("../../targets/invoke/target.sh")
	if err != nil {
		t.Fatal(err)
	}
	rule := strings.Join(wampOwnerRule("$p"), " ")
	if !strings.Contains(string(b), rule) || !strings.Contains(string(b), "WAMP_GUARD_PORTS=\""+strings.Join(invokeWAMPPorts, " ")+"\"") {
		t.Fatalf("target.sh setzt nicht %q für %v", rule, invokeWAMPPorts)
	}
}
