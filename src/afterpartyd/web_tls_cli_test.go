package main

import (
	"os"
	"path/filepath"
	"testing"
)

// -web-tls meldet genau, was der Dienst beim Start aus der config macht (gleicher Leser, gleiche Regeln): "off" nur,
// wenn newHTTPS kein HTTPS einrichtet. Anführungszeichen, Leerraum und doppelte Schlüssel wie in der Datei.
func TestWebTLSModeMatchesDaemon(t *testing.T) {
	cases := []struct{ cfg, mode, port string }{
		{`WEB_TLS="on"`, "on", "443"},
		{`WEB_TLS=on`, "on", "443"},
		{`WEB_TLS='on'`, "on", "443"},
		{`WEB_TLS=""`, "off", "443"},
		{``, "off", "443"},
		{"WEB_TLS=\"on\"\nWEB_TLS=\"\"", "off", "443"},
		{"WEB_TLS=\"\"\nWEB_TLS=\"on\"", "on", "443"},
		{`  WEB_TLS="on"  `, "", ""},
		{`WEB_TLS="on "`, "", ""},
		{`WEB_TLS="ON"`, "", ""},
		{`# WEB_TLS="on"`, "off", "443"},
		{"WEB_TLS=\"on\"\nWEB_TLS_PORT=\"8443\"", "on", "8443"},
		{`WEB_TLS="acme"`, "acme", "443"},
	}
	for _, c := range cases {
		d := t.TempDir()
		p := filepath.Join(d, "config")
		os.WriteFile(p, []byte(c.cfg+"\n"), 0o600)
		cfg := &shellConfig{path: p}
		mode, port := webTLSMode(cfg)
		h, err := newHTTPS(&shellConfig{path: p}, d)
		daemonOn := h != nil && err == nil
		if (mode != "off") != daemonOn {
			t.Errorf("%q: -web-tls meldet %q, der Dienst richtet HTTPS ein: %v", c.cfg, mode, daemonOn)
		}
		if c.mode != "" && (mode != c.mode || port != c.port) {
			t.Errorf("%q: %s %s, erwartet %s %s", c.cfg, mode, port, c.mode, c.port)
		}
	}
}
