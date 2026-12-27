package main

// Sendspin-Pairing über Home Assistant (ESPHome-API 1.15): Home Assistant liest die Kennung des Sendspin-Clients aus
// den Fähigkeiten und reicht auf Anfrage von Music Assistant dessen Pairing-Token weiter; Music Assistant koppelt dann
// ohne Bestätigung (esphome/sendspin.py in Home Assistant 2026.12). Beides kommt von sendspin-cli über seinen
// Steuer-Socket (nur root, services/sendspin.sh). Der Token ist ein dauerhaftes Geheimnis: nie protokollieren.

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"afterparty/esphomeapi"
)

var (
	sendspinCLI    = filepath.Join(dataDir, "bin", "sendspin-cli")
	sendspinSock   = filepath.Join(runDir, "sendspin-cli", "control.sock")
	sendspinGoSock = filepath.Join(runDir, "sendspin-player", "control.sock") // sendspin-go
)

// sendspinUIDFn: Benutzer von sendspin-cli (SENDSPIN_UID, services/sendspin.sh); 0 = root. main setzt es auf die config.
var sendspinUIDFn = func() int { return 0 }

// runSendspinCtl: ein Befehl an den laufenden sendspin-cli, Antwort auf stdout (höchstens 5 s und 64 KiB). Mit
// SENDSPIN_UID läuft auch dieser Client als derselbe Benutzer: root spricht nie selbst mit dessen Prozess.
func runSendspinCtl(cmd string) ([]byte, error) {
	if err := ctlSockOK(sendspinSock); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c := sendspinCtlCmd(ctx, cmd)
	const max = 64 << 10
	var out bytes.Buffer
	c.Stdout = &limitedBuffer{b: &out, max: max + 1}
	if err := c.Run(); err != nil {
		return nil, err
	}
	if out.Len() > max {
		return nil, errors.New("sendspin-cli: reply too long")
	}
	return out.Bytes(), nil
}

// sendspinCtlCmd: Aufruf des Clients, der Befehl zuerst (sendspin-cli lehnt Optionen davor ab). Ohne root aus der
// lesbaren Kopie des Programms ($D ist nur für root zugänglich).
func sendspinCtlCmd(ctx context.Context, cmd string) *exec.Cmd {
	uid := sendspinUIDFn()
	if uid <= 0 {
		return exec.CommandContext(ctx, sendspinCLI, cmd, "--control-socket", sendspinSock)
	}
	c := exec.CommandContext(ctx, filepath.Join(runDir, "afterparty-sendspin", "bin", "sendspin-cli"), cmd,
		"--control-socket", sendspinSock)
	id := uint32(uid)
	c.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: id, Gid: id, Groups: []uint32{}}}
	return c
}

// ctlOwner: Benutzer, dem Socket und Gegenüber gehören müssen (SENDSPIN_UID, sonst root bzw. der eigene)
func ctlOwner(sock string) int {
	if sock == sendspinGoSock { // läuft immer als root, auch mit SENDSPIN_UID
		return os.Geteuid()
	}
	if u := sendspinUIDFn(); u > 0 {
		return u
	}
	return os.Geteuid()
}

// ctlSockOK: schnelle Vorprüfung vor dem Verbinden (das Tor ist peerUID nach dem Verbinden): nur ein echter Socket (kein Verweis, keine Datei), der dem Benutzer von sendspin-cli gehört.
func ctlSockOK(sock string) error {
	fi, err := os.Lstat(sock)
	if err != nil {
		return err
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if fi.Mode()&os.ModeSocket == 0 || !ok || int(st.Uid) != ctlOwner(sock) {
		return errors.New("sendspin-cli control socket: not a socket of the expected user")
	}
	return nil
}

// sendspinPairs: spielt sendspin-cli (koppelt mit Token)? Dieselbe Wahl wie services/sendspin.sh.
func (s *esphomeSvc) sendspinPairs() bool {
	if !sendspinCLIConfigured(s.a.cfg) {
		return false
	}
	s.mu.Lock()
	bin := s.sendspinBin
	s.mu.Unlock()
	if bin == "" {
		bin = sendspinCLI
	}
	_, err := os.Stat(bin)
	return err == nil
}

func (s *esphomeSvc) ctl(cmd string) ([]byte, error) {
	s.mu.Lock()
	run := s.sendspinRun
	s.mu.Unlock()
	if run != nil {
		return run(cmd)
	}
	return runSendspinCtl(cmd)
}

// Capabilities: Sprachfunktionen wie in der Geräteinfo, dazu der Sendspin-Client. Seine Kennung bleibt leer, solange
// er nicht läuft; Home Assistant fragt dann mit wachsendem Abstand erneut.
func (s *esphomeSvc) Capabilities() esphomeapi.DeviceCapabilitiesResponse {
	r := esphomeapi.DeviceCapabilitiesResponse{VoiceAssistant: esphomeapi.VoiceAssistantCapabilities{FeatureFlags: s.voiceFlags()}}
	if !s.sendspinPairs() {
		return r
	}
	r.Sendspin.FeatureFlags = esphomeapi.SendspinFeaturePairingToken
	if out, err := s.ctl("status-kv"); err == nil {
		for _, l := range strings.Split(string(out), "\n") {
			if v, ok := strings.CutPrefix(l, "client_id="); ok {
				r.Sendspin.ClientID = strings.TrimSpace(v)
			}
		}
	}
	return r
}

// SendspinPairingToken: der Token von sendspin-cli; "noch nicht bereit", solange er nicht antwortet.
func (s *esphomeSvc) SendspinPairingToken() esphomeapi.SendspinPairingTokenResponse {
	if !s.sendspinPairs() {
		return esphomeapi.SendspinPairingTokenResponse{Status: esphomeapi.SendspinTokenDisabled}
	}
	out, err := s.ctl("pair-token")
	tok := strings.TrimSpace(string(out))
	if err != nil || tok == "" {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			err = errors.New(ee.String()) // nur der Exit-Status, nie die Ausgabe
		}
		logf("ESPHome API: Sendspin pairing token not available yet (%v)", err)
		return esphomeapi.SendspinPairingTokenResponse{Status: esphomeapi.SendspinTokenNotReady}
	}
	logf("ESPHome API: Sendspin pairing token handed to Home Assistant")
	return esphomeapi.SendspinPairingTokenResponse{Status: esphomeapi.SendspinTokenOK, Token: tok}
}
