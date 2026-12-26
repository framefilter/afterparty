package main

import (
	"bytes"
	"encoding/base64"
	"path/filepath"
	"testing"

	"afterparty/esphomeapi"
)

// Home Assistant fügt den Lautsprecher hinzu: danach hört er auf sein Aktivierungswort, auch wenn der Sprachassistent
// aus einer älteren Version noch aus war. Die Verbindung, über die der Schlüssel kommt, bleibt dabei bestehen. Wer ihn
// später ausschaltet, bei dem bleibt er aus.
func TestVoiceComesOnWhenAdded(t *testing.T) {
	ta := newTestApp(t, "2026-10-05 07:00:00")
	dir := t.TempDir()
	portsFile, esphomeKeyFile = filepath.Join(dir, "ports.afterpartyd"), filepath.Join(dir, "esphome.key")
	wakeDir = testWakeDir(t)
	ta.st.Update(func(s *Settings) { s.Voice = VoiceSettings{Mode: "local", DuckDB: 20} })
	ta.voice = newVoice(ta.app)
	s := newESPHome(ta.app)
	s.addr, s.mac = "127.0.0.1:0", "02:00:00:00:00:01"
	ta.esphome = s
	s.Apply()
	t.Cleanup(s.stop)
	if s.DeviceInfo().VoiceAssistantFeatureFlags != 0 {
		t.Fatal("Ausgangslage: Sprachassistent an")
	}
	setKey := func(c *esphomeapi.Client, b byte) []byte {
		t.Helper()
		key := bytes.Repeat([]byte{b}, 32)
		c.Send(&esphomeapi.NoiseEncryptionSetKeyRequest{Key: []byte(base64.StdEncoding.EncodeToString(key))})
		expectMsg(t, c, 125)
		return key
	}
	c, err := esphomeapi.Dial(s.Addr(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	key := setKey(c, 7)
	if v := ta.st.Voice(); !v.Enabled || v.Mic == "" || s.DeviceInfo().VoiceAssistantFeatureFlags == 0 {
		t.Fatalf("nach dem Hinzufügen: %+v", v)
	}
	ta.st.Update(func(s *Settings) { s.Voice.Enabled = false })
	c2, err := esphomeapi.Dial(s.Addr(), key)
	if err != nil {
		t.Fatal(err)
	}
	defer c2.Close()
	setKey(c2, 8)
	if ta.st.Voice().Enabled {
		t.Fatal("neuer Schlüssel schaltet den ausgeschalteten Sprachassistenten ein")
	}
}
