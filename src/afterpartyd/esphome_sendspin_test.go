package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"afterparty/esphomeapi"
)

// sendspinFake: sendspin-cli über den Steuer-Socket nachgebildet; ruft auf, was die Befehle tun.
func sendspinFake(t *testing.T, s *esphomeSvc, status, token string, err error) *[]string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "sendspin-cli")
	os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755)
	var calls []string
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sendspinBin = bin
	s.sendspinRun = func(cmd string) ([]byte, error) {
		calls = append(calls, cmd) // nur die Tests ohne Verbindung lesen calls
		if err != nil {
			return nil, err
		}
		if cmd == "status-kv" {
			return []byte(status), nil
		}
		return []byte(token), nil
	}
	return &calls
}

// Pairing über Home Assistant (ESPHome-API 1.15, esphome/sendspin.py in Home Assistant 2026.12): Fähigkeit mit der
// Kennung des Clients und Token aus sendspin-cli, nur solange sendspin-cli der Sendspin-Player ist.
func TestESPHomeSendspinPairing(t *testing.T) {
	ta, s := esphomeSetup(t, "")
	calls := sendspinFake(t, s, "version=1\nname=Test\nclient_id=rhLx_9\nconnected=1\n", "tok-123\n", nil)

	// ohne festen Server spielt sendspin-go: keine Fähigkeit, Token abgeschaltet
	if c := s.Capabilities(); c.Sendspin.FeatureFlags != 0 || c.Sendspin.ClientID != "" {
		t.Fatalf("ohne SENDSPIN_SERVER: %+v", c)
	}
	if r := s.SendspinPairingToken(); r.Status != esphomeapi.SendspinTokenDisabled || r.Token != "" {
		t.Fatalf("ohne SENDSPIN_SERVER: %+v", r)
	}
	ta.cfg.Set(map[string]string{"SENDSPIN_SERVER": "ma.local:8927"})
	c := s.Capabilities()
	if c.Sendspin.FeatureFlags != esphomeapi.SendspinFeaturePairingToken || c.Sendspin.ClientID != "rhLx_9" {
		t.Fatalf("%+v", c)
	}
	if c.VoiceAssistant.FeatureFlags != s.voiceFlags() || c.VoiceAssistant.FeatureFlags == 0 {
		t.Fatalf("Sprachfunktionen fehlen: %+v", c)
	}
	if r := s.SendspinPairingToken(); r.Status != esphomeapi.SendspinTokenOK || r.Token != "tok-123" {
		t.Fatalf("%+v", r)
	}
	if strings.Join(*calls, " ") != "status-kv pair-token" {
		t.Fatalf("Aufrufe %q", *calls)
	}
	for _, kv := range []map[string]string{{"SENDSPIN_CLIENT": "go"}, {"SENDSPIN_CLIENT": "", "SERVICE_SENDSPIN": "off"}} {
		ta.cfg.Set(kv)
		if c := s.Capabilities(); c.Sendspin.FeatureFlags != 0 {
			t.Fatalf("%v: %+v", kv, c)
		}
		if r := s.SendspinPairingToken(); r.Status != esphomeapi.SendspinTokenDisabled {
			t.Fatalf("%v: %+v", kv, r)
		}
	}
}

// sendspin-cli läuft (noch) nicht: Kennung leer (Home Assistant fragt später erneut), Token "noch nicht bereit".
func TestESPHomeSendspinNotRunning(t *testing.T) {
	ta, s := esphomeSetup(t, "")
	ta.cfg.Set(map[string]string{"SENDSPIN_SERVER": "ma.local:8927"})
	sendspinFake(t, s, "", "", errors.New("no control socket"))
	c := s.Capabilities()
	if c.Sendspin.FeatureFlags != esphomeapi.SendspinFeaturePairingToken || c.Sendspin.ClientID != "" {
		t.Fatalf("%+v", c)
	}
	if r := s.SendspinPairingToken(); r.Status != esphomeapi.SendspinTokenNotReady || r.Token != "" {
		t.Fatalf("%+v", r)
	}
	// Leere Antwort: kein Token
	sendspinFake(t, s, "client_id=\n", "\n", nil)
	if r := s.SendspinPairingToken(); r.Status != esphomeapi.SendspinTokenNotReady {
		t.Fatalf("leerer Token: %+v", r)
	}
}

// Aufruf von sendspin-cli: der Befehl zuerst, dann der Steuer-Socket (sendspin-cli lehnt Optionen davor ab).
func TestSendspinCtlArgs(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "sendspin-cli")
	os.WriteFile(bin, []byte("#!/bin/sh\n[ \"$1\" = status-kv ] && [ \"$2\" = --control-socket ] && [ -n \"$3\" ] || exit 1\necho client_id=x\n"), 0o755)
	old, oldSock := sendspinCLI, sendspinSock
	sendspinCLI, sendspinSock = bin, filepath.Join(dir, "c.sock")
	t.Cleanup(func() { sendspinCLI, sendspinSock = old, oldSock })
	ctlListener(t, sendspinSock, "")
	if out, err := runSendspinCtl("status-kv"); err != nil || string(out) != "client_id=x\n" {
		t.Fatalf("%q %v", out, err)
	}
}
