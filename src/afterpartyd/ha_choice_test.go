package main

import (
	"bytes"
	"encoding/base64"
	"net"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"afterparty/esphomeapi"
)

// Ohne Home Assistant (HOME_ASSISTANT="off"): kein offener Port, keine Ankündigung, und die Wahl überlebt einen Neustart.
// Die Weboberfläche schaltet um, ohne Neustart.
func TestWithoutHomeAssistant(t *testing.T) {
	start, _ := newSpeaker(t)
	s := start()
	s.stop()
	announced := 0
	s.zc = func(string, int, []string) func() { announced++; return func() { announced-- } }
	s.a.cfg.Set(map[string]string{"HOME_ASSISTANT": "off"})
	s.Apply()
	ports := func() string { b, _ := os.ReadFile(portsFile); return string(b) }
	if s.running() || announced != 0 || strings.Contains(ports(), "tcp 6053") || !s.Status().Off {
		t.Fatalf("aus: läuft %v, angekündigt %d, %+v\n%s", s.running(), announced, s.Status(), ports())
	}
	put := func(link string) error {
		return (&webServer{app: s.a}).putSettings("haLink", httptest.NewRequest("PUT", "/api/settings/haLink", strings.NewReader(`{"link":"`+link+`"}`)))
	}
	for _, c := range []struct {
		link string
		on   bool
	}{{"esphome", true}, {"none", false}, {"esphome", true}} {
		addr := s.Addr()
		if err := put(c.link); err != nil {
			t.Fatal(err)
		}
		if s.running() != c.on || (announced == 1) != c.on || strings.Contains(ports(), "tcp 6053") != c.on || s.Status().Off == c.on {
			t.Fatalf("%s: läuft %v, angekündigt %d, %+v", c.link, s.running(), announced, s.Status())
		}
		if !c.on {
			if conn, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
				conn.Close()
				t.Fatal("Port noch offen")
			}
			s.a.voice.Apply() // andere Einstellungen wecken die Verbindung nicht wieder
			if s.running() {
				t.Fatal("Verbindung kam von selbst zurück")
			}
		}
	}
}

// Nach "Alle Einstellungen löschen" setzt, wer die Seite zuerst öffnet, ihr Passwort. Kommt der Lautsprecher vorher nach
// Home Assistant, geht die Seite aus; mit einem Passwort (Lautsprecher in Gebrauch) bleibt sie an.
func TestAddingClosesPageWithoutPassword(t *testing.T) {
	for _, open := range []bool{true, false} {
		start, _ := newSpeaker(t)
		s := start()
		if open {
			os.WriteFile(passwordOpenFile(s.a.cfg), nil, 0o600)
		}
		p, _ := newTestPage(&testApp{app: s.a}, freePort(t))
		t.Cleanup(func() { p.Set(false) })
		if err := p.Start(); err != nil {
			t.Fatal(err)
		}
		c := dialESPHome(t, s, make([]byte, 32))
		c.Send(&esphomeapi.NoiseEncryptionSetKeyRequest{Key: []byte(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)))})
		expectMsg(t, c, 125)
		if open && !waitFor(func() bool { return !p.On() }) {
			t.Fatal("Seite ohne Passwort blieb nach dem Hinzufügen offen")
		}
		if !open {
			time.Sleep(200 * time.Millisecond)
			if !p.On() {
				t.Fatal("Seite mit Passwort ging beim Hinzufügen aus")
			}
		}
	}
}
