package main

import (
	"path/filepath"
	"testing"
)

// B12: WEB_UI="off" schaltet die Weboberfläche ab (kein Port, keine Ankündigung; die Firewall schließt ihn, hook.sh).
func TestWebUIOffSwitch(t *testing.T) {
	cfg := &shellConfig{path: filepath.Join(t.TempDir(), "config")}
	for _, c := range []struct {
		v   string
		off bool
	}{{"", false}, {"on", false}, {"off", true}} {
		cfg.Set(map[string]string{"WEB_UI": c.v})
		if webUIOff(cfg) != c.off {
			t.Fatalf("WEB_UI=%q: aus=%v", c.v, !c.off)
		}
		if p := announcePort(cfg, ":80", false); (p == 0) != c.off {
			t.Fatalf("WEB_UI=%q: angekündigter Port %d", c.v, p)
		}
	}
	cfg.Set(map[string]string{"WEB_UI": "", "WEB_TLS_PORT": "8443"})
	if p := announcePort(cfg, ":80", true); p != 8443 {
		t.Fatalf("HTTPS: Port %d", p)
	}
}
