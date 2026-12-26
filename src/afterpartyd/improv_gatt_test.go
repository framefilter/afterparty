package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"strings"
	"testing"
	"time"
)

func le(b []byte) uint16 { return binary.LittleEndian.Uint16(b) }

// pdu: Befehl mit Handles und Daten.
func pdu(op byte, hs []uint16, data ...byte) []byte {
	p := []byte{op}
	for _, h := range hs {
		p = append(p, le16(h)...)
	}
	return append(p, data...)
}

// improvChars erkundet das Gerät wie BlueZ (Dienste, dann Merkmale) und liefert die Handles der Werte von Improv.
func improvChars(t *testing.T, s *gattServer) func(string) uint16 {
	t.Helper()
	var start, end uint16
	for h, r := uint16(1), []byte(nil); ; {
		if r = s.handle(pdu(0x10, []uint16{h, 0xffff}, 0x00, 0x28)); r[0] == 1 {
			break
		}
		for p := r[2:]; len(p) >= int(r[1]); p = p[r[1]:] {
			if bytes.Equal(p[4:r[1]], improvUUID("0")) {
				start, end = le(p), le(p[2:])
			}
			h = le(p[2:]) + 1
		}
	}
	if start == 0 {
		t.Fatal("Dienst Improv nicht gefunden")
	}
	chars := map[string]uint16{}
	for h := start; h <= end; {
		r := s.handle(pdu(0x08, []uint16{h, end}, 0x03, 0x28))
		if r[0] == 1 {
			break
		}
		for p := r[2:]; len(p) >= int(r[1]); p = p[r[1]:] {
			chars[string(p[5:r[1]])] = le(p[3:])
			h = le(p) + 1
		}
	}
	if len(chars) != 5 {
		t.Fatalf("%d Merkmale", len(chars))
	}
	return func(n string) uint16 { return chars[string(improvUUID(n))] }
}

// wifiCommand: Befehl "WLAN-Daten" mit Prüfsumme.
func wifiCommand(ssid, pass string) []byte {
	c := append([]byte{1, byte(len(ssid) + len(pass) + 2), byte(len(ssid))}, ssid...)
	c = append(append(c, byte(len(pass))), pass...)
	sum := byte(0)
	for _, b := range c {
		sum += b
	}
	return append(c, sum)
}

func wantAnswer(t *testing.T, got []byte, want ...byte) {
	t.Helper()
	if !bytes.Equal(got[:min(len(got), len(want))], want) {
		t.Fatalf("Antwort % x, erwartet % x", got, want)
	}
}

func wantNotes(t *testing.T, notes chan []byte, want [][]byte) {
	t.Helper()
	for _, w := range want {
		select {
		case n := <-notes:
			if n[0] != 0x1b || n[1] != w[0] || !bytes.Equal(n[3:], w[1:]) {
				t.Fatalf("Meldung % x, erwartet % x", n, w)
			}
		case <-time.After(time.Second):
			t.Fatalf("keine Meldung % x", w)
		}
	}
}

// Der ganze Ablauf, einmal erfolgreich (Daten in Stücken von 20 Byte), einmal mit falschem Passwort (langes Schreiben).
func TestImprovDiscoverAndProvision(t *testing.T) {
	ssid, pass := strings.Repeat("n", 20), strings.Repeat("p", 30)
	for _, fail := range []bool{false, true} {
		notes, auth := make(chan []byte, 20), &improvAuth{}
		var got string
		s := newGATT("Afterparty 000001", func(b []byte) error { notes <- b; return nil }, func(n, p string) error {
			if got = n + " " + p; fail {
				return errors.New("no network in time")
			}
			return nil
		}, auth, t.Logf)
		wantAnswer(t, s.handle([]byte{2, 0xf7, 0}), 3, 23, 0)
		c := improvChars(t, s)
		for _, n := range []string{"1", "2", "4"} {
			h := c(n) + 1
			wantAnswer(t, s.handle(pdu(4, []uint16{h, h}))[4:], 2, 0x29)
			wantAnswer(t, s.handle(pdu(0x12, []uint16{h}, 1, 0)), 0x13)
		}
		// Ohne Tastendruck: kein WLAN
		wantAnswer(t, s.handle(pdu(0x0a, []uint16{c("1")})), 0x0b, improvAwaiting)
		s.rpc(wifiCommand(ssid, pass))
		wantNotes(t, notes, [][]byte{{byte(c("2")), 0}, {byte(c("2")), improvNotAuthorized}})
		if got != "" || !s.refresh() {
			t.Fatal("ohne Freigabe verbunden")
		}
		auth.press()
		if s.refresh() {
			t.Fatal("wartet noch nach dem Tastendruck")
		}
		wantNotes(t, notes, [][]byte{{byte(c("1")), improvAuthorized}})
		wantAnswer(t, s.handle(pdu(0x0a, []uint16{c("3")})), 1) // Befehle sind nicht lesbar
		cmd := wifiCommand(ssid, pass)
		if fail {
			for o := 0; o < len(cmd); o += 18 {
				p := pdu(0x16, []uint16{c("3"), uint16(o)}, clipBytes(cmd[o:], 18)...)
				wantAnswer(t, s.handle(p)[1:], p[1:]...)
			}
			wantAnswer(t, s.handle([]byte{0x18, 1}), 0x19)
			wantNotes(t, notes, [][]byte{{byte(c("2")), 0}, {byte(c("1")), 3}, {byte(c("2")), 3}, {byte(c("1")), 2}})
		} else {
			for o := 0; o < len(cmd); o += 20 {
				wantAnswer(t, s.handle(pdu(0x12, []uint16{c("3")}, clipBytes(cmd[o:], 20)...)), 0x13)
			}
			wantNotes(t, notes, [][]byte{{byte(c("2")), 0}, {byte(c("1")), 3}, {byte(c("1")), 4}, {byte(c("4")), 1, 0, 1}})
		}
		if got != ssid+" "+pass {
			t.Fatalf("angekommen: %q", got)
		}
	}
}

func TestImprovGarbage(t *testing.T) {
	s := newGATT("x", func([]byte) error { return nil }, func(string, string) error { return nil }, &improvAuth{}, func(string, ...any) {})
	for op := 0; op < 256; op++ {
		for n := 0; n < 12; n++ {
			for _, f := range []byte{0, 1, 0xff} {
				if r := s.handle(append([]byte{byte(op)}, bytes.Repeat([]byte{f}, n)...)); len(r) > attMTU {
					t.Fatalf("%d bytes", len(r))
				}
			}
		}
	}
}

func TestImprovNothingAfterClose(t *testing.T) {
	sent := 0
	s := newGATT("x", func([]byte) error { sent++; return nil }, nil, &improvAuth{}, t.Logf)
	s.write(s.hs["state"]+1, []byte{1, 0})
	s.set("state", []byte{3})
	s.close()
	s.set("state", []byte{4})
	if sent != 1 {
		t.Fatalf("%d notifications", sent)
	}
}

func TestImprovWifiSettings(t *testing.T) {
	for _, d := range [][]byte{nil, {0}, {0, 0}, {5, 'a', 0}, {1, 'a', 2, 'b'}, {1, 'a', 0, 'b'}, {255, 255}} {
		if n, p, ok := wifiSettings(d); ok {
			t.Errorf("% x angenommen: %q, %q", d, n, p)
		}
	}
	if n, p, ok := wifiSettings([]byte{2, 'a', 'b', 1, 'c'}); !ok || n != "ab" || p != "c" {
		t.Fatalf("%q, %q, %v", n, p, ok)
	}
}
