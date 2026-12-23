package main

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"

	"afterparty/esphomeapi"
)

func addrs(l []netip.Addr) string {
	var s []string
	for _, a := range l {
		s = append(s, a.String())
	}
	return strings.Join(s, ",")
}

// Erlaubte Gegenstellen: Voice.Allow, sonst der Rechner aus der Home-Assistant-URL, aber nur als IP-Adresse. Ein Name
// wird nie aufgelöst (eine gefälschte DNS- oder mDNS-Antwort brächte sonst still eine fremde Adresse in die Liste).
// Schleife, Link-lokal, Multicast und unbestimmte Adressen zählen nicht.
func TestVoiceAllowSources(t *testing.T) {
	cases := []struct{ allow, url, want string }{
		{"192.168.1.10", "http://192.168.1.20:8123", "192.168.1.10"}, // eingetragen geht vor
		{"", "http://192.168.1.20:8123", "192.168.1.20"},
		{"", "https://homeassistant.local:8123/", ""},
		{"", "http://127.0.0.1:8123", ""},
		{"", "http://[fe80::1]:8123", ""},
		{"", "http://169.254.10.1:8123", ""},
		{"", "http://224.0.0.1", ""},
		{"", "http://[::]:8123", ""},
		{"", "", ""},
	}
	for _, c := range cases {
		s := Settings{Voice: VoiceSettings{Allow: c.allow}, HA: HASettings{URL: c.url}}
		if got := addrs(resolveAllow(s)); got != c.want {
			t.Errorf("allow %q url %q: %q, erwartet %q", c.allow, c.url, got, c.want)
		}
	}
}

// Auf Wunsch der Oberfläche (angemeldet) löst afterpartyd den Namen aus der URL einmal auf und zeigt die Adressen;
// gespeichert werden sie erst, wenn der Nutzer sie als erlaubte Adresse übernimmt.
func TestHAAddressLookup(t *testing.T) {
	lookup := func(_ context.Context, host string) ([]netip.Addr, error) {
		if host != "homeassistant.local" {
			return nil, &net.DNSError{Err: "no such host", Name: host}
		}
		return []netip.Addr{netip.MustParseAddr("192.168.1.21"), netip.MustParseAddr("fe80::1"), netip.MustParseAddr("127.0.0.1"),
			netip.MustParseAddr("224.0.0.251"), netip.MustParseAddr("::ffff:192.168.1.22")}, nil
	}
	got, err := haAddresses("https://homeassistant.local:8123/", lookup)
	if err != nil || addrs(got) != "192.168.1.21,192.168.1.22" {
		t.Fatalf("%v %v", got, err)
	}
	if _, err := haAddresses("http://unknown.invalid:8123", lookup); err == nil {
		t.Fatal("unbekannter Name ohne Fehler")
	}
	if _, err := haAddresses("", lookup); err == nil {
		t.Fatal("ohne URL kein Fehler")
	}
}

// Ohne erlaubte Adresse bleibt der Port der ESPHome-API zu und die Oberfläche sagt, was dem Sprachassistenten fehlt;
// mit der URL von Home Assistant (als IP-Adresse) geht er auf und bedient nur diese Adresse.
func TestVoiceFailsClosed(t *testing.T) {
	ta := newTestApp(t, "2026-10-05 07:00:00")
	ta.st.Update(func(s *Settings) { s.Voice = VoiceSettings{Enabled: true, Mic: "plughw:9,0", Mode: "button"} })
	dir := t.TempDir()
	portsFile, esphomeKeyFile = filepath.Join(dir, "ports.afterpartyd"), filepath.Join(dir, "esphome.key")
	v := newVoice(ta.app)
	ta.voice = v
	s := newESPHome(ta.app)
	s.addr, s.zc, s.mac = "127.0.0.1:0", nil, "02:00:00:00:00:01"
	ta.esphome = s
	t.Cleanup(s.stop)
	v.Apply()
	v.mu.Lock()
	errEn := v.errEn
	v.mu.Unlock()
	if s.Addr() != "" {
		t.Fatal("Port offen ohne erlaubte Adresse")
	}
	if !strings.Contains(errEn, "Home Assistant") {
		t.Fatalf("Hinweis fehlt: %q", errEn)
	}
	// Name statt Adresse: bleibt zu, ohne aufzulösen
	ta.st.Update(func(s *Settings) { s.HA.URL = "http://homeassistant.local:8123" })
	v.Apply()
	if s.Addr() != "" {
		t.Fatal("Port offen mit einem Namen in der URL")
	}
	ta.st.Update(func(s *Settings) { s.HA.URL = "http://192.0.2.7:8123" })
	v.Apply()
	if s.Addr() == "" {
		t.Fatal("Port bleibt zu, obwohl die URL von Home Assistant eingetragen ist")
	}
	if a := v.allowList(); addrs(a) != "192.0.2.7" {
		t.Fatalf("erlaubt: %v", a)
	}
	if _, err := esphomeapi.Dial(s.Addr(), s.Key()); err == nil {
		t.Fatal("andere Adresse als Home Assistant bedient")
	}
}

// Ein API-Schlüssel ändert die erlaubten Adressen nie: weder über die Einstellungen noch nebenbei.
func TestVoiceAllowNotByAPIKey(t *testing.T) {
	ta := newTestApp(t, "2026-01-01 12:00:00")
	ta.st.Update(func(s *Settings) { s.Voice = VoiceSettings{Enabled: true, Mic: "afterparty_mic"} })
	ts := loadTokens(filepath.Join(t.TempDir(), "tokens.json"))
	full, _, _ := ts.Create("Home Assistant", "full")
	w := &webServer{app: ta.app, login: newLoginState(hashPassword("geheim1")), tokens: ts}
	srv := httptest.NewServer(w.routes())
	defer srv.Close()
	for _, c := range []struct{ method, path, body string }{
		{"GET", "/api/status", ""},
		{"PUT", "/api/settings/voice", `{"enabled":true,"mic":"afterparty_mic","allow":"192.0.2.66"}`},
		{"PUT", "/api/settings/homeAssistant", `{"url":"http://192.0.2.66:8123"}`},
	} {
		req, _ := http.NewRequest(c.method, srv.URL+c.path, strings.NewReader(c.body))
		req.Header.Set("Authorization", "Bearer "+full)
		if r, err := http.DefaultClient.Do(req); err == nil {
			r.Body.Close()
		}
	}
	s := ta.st.Snapshot()
	if s.Voice.Allow != "" || s.HA.URL != "" {
		t.Fatalf("API-Schlüssel hat die Adresse gesetzt: allow %q, url %q", s.Voice.Allow, s.HA.URL)
	}
}
