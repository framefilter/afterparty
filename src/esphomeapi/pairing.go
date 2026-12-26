package esphomeapi

// Koppeln, wie bei jedem ESPHome-Gerät ohne festen Schlüssel: Ein neues Gerät hat keinen. Home Assistant entdeckt es,
// verbindet sich unverschlüsselt (oder mit dem allgemein bekannten Null-Schlüssel), und gibt ihm beim Hinzufügen einen
// eigenen (NoiseEncryptionSetKeyRequest). Ab dann gilt nur noch dieser. Wird das Gerät in Home Assistant entfernt,
// nimmt Home Assistant ihn zurück (leerer Schlüssel), und es ist wieder neu.
//
// Vor dem Koppeln gibt es nur, was Home Assistant zum Hinzufügen braucht (pairingMessage): was das Gerät ist und welche
// Aktivierungswörter es kennt. Keine Befehle, keine Zustände, kein Ton vom Mikrofon.

import (
	"bytes"
	"encoding/base64"
	"time"
)

// Zeit für Home Assistant, das Hinzufügen über die erste Verbindung abzuschließen (danach liest es die Aktivierungswörter),
// und dann, sich selbst zu trennen. ESPHome wartet nur 100 ms; dabei kann Home Assistant die Einrichtung abbrechen.
const (
	keySwitchDelay = 1500 * time.Millisecond
	keySwitchGrace = time.Second
)

// pairingMessage: erlaubt, solange das Gerät keinen Schlüssel hat.
func pairingMessage(m Message) bool {
	switch m.(type) {
	case *HelloRequest, *AuthenticationRequest, *DisconnectRequest, *DisconnectResponse, *PingRequest, *PingResponse,
		*DeviceInfoRequest, *DeviceCapabilitiesRequest, *ListEntitiesRequest, *VoiceAssistantConfigurationRequest,
		*NoiseEncryptionSetKeyRequest:
		return true
	}
	return false
}

// setKey: Schlüssel übernehmen (Base64; leer: zurücknehmen), gespeichert vor der Antwort. Nur über eine Verbindung, die
// nach den jetzt gültigen Regeln zustande kam: Eine von vor dem Koppeln ändert danach nichts mehr.
func (s *Server) setKey(c *Conn, b64 []byte) bool {
	var key []byte
	if len(b64) > 0 {
		k, err := base64.StdEncoding.DecodeString(string(b64))
		if err != nil || len(k) != 32 || bytes.Equal(k, make([]byte, 32)) {
			s.logf("ESPHome API: unusable encryption key from %s", c.Remote)
			return false
		}
		key = k
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.SaveKey == nil || c.gen != s.gen {
		return false
	}
	r, err := newKey(key)
	if err != nil {
		return false
	}
	if err := s.SaveKey(key); err != nil {
		s.logf("ESPHome API: encryption key not saved: %v", err)
		return false
	}
	s.psk, s.gen = r, s.gen+1
	if key != nil {
		s.logf("ESPHome API: added to Home Assistant (%s), encryption key set", c.Remote)
	} else {
		s.logf("ESPHome API: removed from Home Assistant (%s), ready to be added again", c.Remote)
	}
	return true
}

// dropOld trennt alle Verbindungen von vor dem Schlüsselwechsel; Home Assistant verbindet sich mit dem neuen wieder.
func (s *Server) dropOld() {
	old := func() (out []*Conn) {
		s.mu.Lock()
		defer s.mu.Unlock()
		for c := range s.conns {
			if c.gen != s.gen {
				out = append(out, c)
			}
		}
		return out
	}
	time.AfterFunc(keySwitchDelay, func() {
		for _, c := range old() {
			c.Send(&DisconnectRequest{})
		}
		time.AfterFunc(keySwitchGrace, func() {
			for _, c := range old() {
				c.Close()
			}
		})
	})
}

// newKey: Antwortender zum Schlüssel; nil: noch keiner, das Gerät ist koppelbar.
func newKey(key []byte) (*noiseResponder, error) {
	if key == nil {
		return nil, nil
	}
	r, err := newResponder(key)
	return &r, err
}
