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
	// Schon vor dem Schlüssel: Home Assistant legt den Satelliten nur an, wenn die erste Auskunft ihn nennt. Kam er erst
	// danach, benannte die Einrichtung alles zweimal um und meldete "Entity not found".
	before := s.DeviceInfo().VoiceAssistantFeatureFlags
	if before == 0 || ta.voice.Status().State != "off" {
		t.Fatalf("vor dem Hinzufügen: Merkmale %d, Zustand %s", before, ta.voice.Status().State)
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
	if v := ta.st.Voice(); !v.Enabled || v.Mic == "" || s.DeviceInfo().VoiceAssistantFeatureFlags != before {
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

// Sprachassistent aus- und wieder einschalten: Home Assistant bleibt verbunden (sonst wären alle Entitäten sekundenlang
// nicht verfügbar), und danach hört der Lautsprecher wieder zu.
func TestVoiceSwitchKeepsConnection(t *testing.T) {
	start, _ := newSpeaker(t)
	s := start()
	key := bytes.Repeat([]byte{7}, 32)
	add := dialESPHome(t, s, make([]byte, 32))
	add.Send(&esphomeapi.NoiseEncryptionSetKeyRequest{Key: []byte(base64.StdEncoding.EncodeToString(key))})
	expectMsg(t, add, 125)
	c := dialESPHome(t, s, key)
	c.Send(&esphomeapi.SubscribeVoiceAssistantRequest{Subscribe: true})
	v := s.a.voice
	wanted := func() bool { _, on := v.micWanted(); return on }
	if !waitFor(wanted) {
		t.Fatal("Ausgangslage: Mikrofon aus")
	}
	for _, on := range []bool{false, true} {
		s.a.st.Update(func(set *Settings) { set.Voice.Enabled = on })
		v.Apply()
		if wanted() != on {
			t.Fatalf("eingeschaltet %v: Mikrofon %v", on, wanted())
		}
	}
	c.Send(&esphomeapi.DeviceInfoRequest{})
	expectMsg(t, c, 10)
}

// Home Assistant kennt den Zustand "Durchsage" des Players nicht (KeyError im Protokoll, die Anzeige blieb stehen). Die
// Firmware von ESPHome meldet ihn deshalb als Wiedergabe.
func TestAnnouncementReportedAsPlaying(t *testing.T) {
	ta := newTestApp(t, "2026-10-05 07:00:00")
	s := newESPHome(ta.app)
	ta.ann.pl.Kind = "announce"
	if st := s.playState(); st != esphomeapi.MediaStatePlaying {
		t.Fatalf("Zustand %d", st)
	}
}
