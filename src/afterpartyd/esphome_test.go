package main

import (
	"bytes"
	"encoding/base64"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"afterparty/esphomeapi"
)

var esphomeTestKey = bytes.Repeat([]byte{0x42}, 32)

// esphomeSetup: gekoppeltes Gerät (Home Assistant über die ESPHome-API) auf 127.0.0.1, Mikrofon liefert Ruhe.
func esphomeSetup(t *testing.T, mic string) (*testApp, *esphomeSvc) {
	ta := newTestApp(t, "2026-10-05 07:00:00")
	ta.st.Update(func(s *Settings) {
		s.HA.Link = "esphome"
		s.Voice = VoiceSettings{Enabled: true, Mic: "plughw:9,0", Mode: "local", WakeWord: "hey_jarvis", DuckDB: 20}
	})
	dir := t.TempDir()
	portsFile = filepath.Join(dir, "ports.afterpartyd")
	esphomeKeyFile = filepath.Join(dir, "esphome.key")
	os.WriteFile(esphomeKeyFile, []byte(base64.StdEncoding.EncodeToString(esphomeTestKey)+"\n"), 0o600)
	wakeDir = testWakeDir(t)
	// zweites Wort zum Umstellen (dasselbe Modell unter anderem Namen)
	b, _ := os.ReadFile(filepath.Join(wakeDir, "hey_jarvis.tflite"))
	os.WriteFile(filepath.Join(wakeDir, "okay_nabu.tflite"), b, 0o644)
	os.WriteFile(filepath.Join(wakeDir, "okay_nabu.json"), []byte(`{"wake_word":"Okay Nabu","trained_languages":["en"],
"micro":{"probability_cutoff":0.97,"sliding_window_size":5}}`), 0o644)
	old := hw
	hw = targets["invoke"] // mit Leuchtring
	t.Cleanup(func() { hw = old })
	ta.sysFn = func() sysStatus { return sysStatus{TempC: 51.5} }
	ta.wifiFn = func() wifiStatus { return wifiStatus{RSSI: -49} }
	ta.btFn = func() btState { return btState{} }
	v := newVoice(ta.app)
	ta.voice = v
	if mic == "" {
		mic = "while :; do head -c 2048 /dev/zero; sleep 0.05; done"
	}
	v.arecord = func(string) *exec.Cmd { return exec.Command("sh", "-c", mic) }
	v.aplay = func(rate, width, ch int) *exec.Cmd { return exec.Command("sh", "-c", "cat >/dev/null") }
	go v.Run()
	t.Cleanup(func() { stopVoice(t, v) })
	s := newESPHome(ta.app)
	s.addr, s.zc, s.mac = "127.0.0.1:0", nil, "02:00:00:00:00:01"
	ta.esphome = s
	s.Apply()
	t.Cleanup(s.stop)
	t.Cleanup(ta.bg.Wait) // vor allem anderen: schreibt sonst in die Dateien des nächsten Tests
	if s.Addr() == "" {
		t.Fatal("ESPHome-API läuft nicht")
	}
	return ta, s
}

func esphomeDial(t *testing.T, s *esphomeSvc) *esphomeapi.Client {
	t.Helper()
	c, err := esphomeapi.Dial(s.Addr(), s.Key())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	c.Send(&esphomeapi.HelloRequest{ClientInfo: "test", APIVersionMajor: 1, APIVersionMinor: 10})
	expectMsg(t, c, 2)
	return c
}

// expectMsg liest bis zur Nachricht des Typs typ (andere werden übersprungen) und liefert ihre Daten.
func expectMsg(t *testing.T, c *esphomeapi.Client, typ uint16) []byte {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		got, b, err := c.Recv(time.Until(deadline))
		if err != nil {
			t.Fatalf("auf %d gewartet: %v", typ, err)
		}
		if got == typ {
			return b
		}
	}
	t.Fatalf("Nachricht %d kam nicht", typ)
	return nil
}

// newSpeaker: ein Lautsprecher ohne Schlüssel. start startet die API (auch noch einmal, wie nach einem Neustart), last
// ist seine letzte Ankündigung im Netz.
func newSpeaker(t *testing.T) (start func() *esphomeSvc, last func() string) {
	ta := newTestApp(t, "2026-10-05 07:00:00")
	dir := t.TempDir()
	portsFile, esphomeKeyFile = filepath.Join(dir, "ports.afterpartyd"), filepath.Join(dir, "esphome.key")
	wakeDir = testWakeDir(t)
	ta.voice = newVoice(ta.app)
	var mu sync.Mutex
	txt := ""
	start = func() *esphomeSvc {
		s := newESPHome(ta.app)
		s.addr, s.mac = "127.0.0.1:0", "02:00:00:00:00:01"
		s.zc = func(_ string, _ int, l []string) func() {
			mu.Lock()
			defer mu.Unlock()
			txt = strings.Join(l, " ") + " "
			return func() {}
		}
		ta.esphome = s
		s.Apply()
		t.Cleanup(s.stop)
		return s
	}
	return start, func() string { mu.Lock(); defer mu.Unlock(); return txt }
}

func dialESPHome(t *testing.T, s *esphomeSvc, key []byte) *esphomeapi.Client {
	t.Helper()
	c, err := esphomeapi.Dial(s.Addr(), key)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

// Neuer Lautsprecher, nichts eingestellt: Er kündigt sich im Netz an, der Port ist offen, und ohne weitere Einstellung
// gibt es einen Sprachassistenten.
func TestESPHomeNewSpeakerIsReady(t *testing.T) {
	start, last := newSpeaker(t)
	s := start()
	if s.Addr() == "" {
		t.Fatal("neuer Lautsprecher: ESPHome-API aus")
	}
	if p, _ := os.ReadFile(portsFile); !slices.Contains(strings.Split(string(p), "\n"), "tcp 6053 esphome") {
		t.Fatalf("Port fehlt in der Firewall: %q", p)
	}
	if a := last(); !strings.Contains(a, "api_encryption_supported=Noise") || !strings.Contains(a, "api_provisioning=zero-psk") || strings.Contains(a, "api_encryption=") {
		t.Fatalf("Ankündigung: %q", a)
	}
	if st := s.Status(); !st.On || st.Paired || st.Error != "" {
		t.Fatalf("%+v", st)
	}
	if s.DeviceInfo().VoiceAssistantFeatureFlags == 0 {
		t.Fatal("ohne weitere Einstellung kein Sprachassistent")
	}
	if _, err := os.Stat(esphomeKeyFile); err == nil {
		t.Fatal("Schlüssel vor dem Hinzufügen")
	}
	// Home Assistant fragt beim Hinzufügen nach den Aktivierungswörtern; ohne Antwort zeigt es "No wake word". Was es dabei
	// zum Laden anbietet, zählt vor dem Koppeln nicht.
	c := dialESPHome(t, s, make([]byte, 32))
	c.Send(&esphomeapi.VoiceAssistantConfigurationRequest{ExternalWakeWords: []esphomeapi.VoiceAssistantExternalWakeWord{{ID: "x",
		WakeWord: "Fremd", ModelType: "micro", ModelSize: 10, ModelHash: strings.Repeat("a", 64), URL: "http://192.0.2.9/x"}}})
	var vc esphomeapi.VoiceAssistantConfigurationResponse
	esphomeapi.Unmarshal(expectMsg(t, c, 122), &vc)
	if !slices.Equal(vc.ActiveWakeWords, []string{"hey_jarvis"}) || slices.ContainsFunc(vc.AvailableWakeWords,
		func(w esphomeapi.VoiceAssistantWakeWord) bool { return w.WakeWord == "Fremd" }) {
		t.Fatalf("Aktivierungswörter vor dem Koppeln: %+v", vc)
	}
}

// Home Assistant koppelt ihn beim Hinzufügen, ohne dass jemand eine Adresse oder einen Schlüssel eintippt. Danach gilt nur
// dieser Schlüssel, auch nach einem Neustart, bis Home Assistant ihn wieder entfernt.
func TestESPHomeNewSpeakerIsAddedByHomeAssistant(t *testing.T) {
	start, last := newSpeaker(t)
	s := start()
	key := bytes.Repeat([]byte{7}, 32)
	c := dialESPHome(t, s, make([]byte, 32))
	c.Send(&esphomeapi.NoiseEncryptionSetKeyRequest{Key: []byte(base64.StdEncoding.EncodeToString(key))})
	expectMsg(t, c, 125)
	if !waitFor(func() bool { return strings.Contains(last(), "api_encryption=Noise") }) || strings.Contains(last(), "api_provisioning") {
		t.Fatalf("Ankündigung nach dem Hinzufügen: %q", last())
	}
	if fi, err := os.Stat(esphomeKeyFile); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("Schlüsseldatei: %v %v", err, fi)
	}
	if !s.Status().Paired {
		t.Fatal("nicht gekoppelt gemeldet")
	}
	s.stop()
	s = start()
	if _, err := esphomeapi.Dial(s.Addr(), make([]byte, 32)); err == nil {
		t.Fatal("nach dem Neustart wieder ohne Schlüssel erreichbar")
	}
	c = dialESPHome(t, s, key)
	// in Home Assistant entfernt: Schlüssel weg, wieder neu
	c.Send(&esphomeapi.NoiseEncryptionSetKeyRequest{})
	expectMsg(t, c, 125)
	if _, err := os.Stat(esphomeKeyFile); err == nil || !waitFor(func() bool { return strings.Contains(last(), "api_provisioning") }) {
		t.Fatalf("entfernt, aber nicht wieder neu: %v, %q", err, last())
	}
}

// Ein gekoppelter Lautsprecher (auch von vor diesem Verfahren) behält seinen Schlüssel; ein falscher wird abgewiesen.
// Eine unbrauchbare Schlüsseldatei zählt als neu, eine unlesbare nicht: Dann bleibt der Port zu.
func TestESPHomeKeyFile(t *testing.T) {
	_, s := esphomeSetup(t, "")
	if string(s.Key()) != string(esphomeTestKey) {
		t.Fatal("anderer Schlüssel als gespeichert")
	}
	if _, err := esphomeapi.Dial(s.Addr(), make([]byte, 32)); err == nil {
		t.Fatal("falscher Schlüssel angenommen")
	}
	p := filepath.Join(t.TempDir(), "esphome.key")
	os.WriteFile(p, []byte("kaputt\n"), 0o600)
	if k, err := loadESPHomeKey(p); k != nil || err != nil {
		t.Fatalf("%x %v", k, err)
	}
	if k, err := loadESPHomeKey(filepath.Dir(p)); k != nil || err == nil {
		t.Fatalf("unlesbar: %x %v", k, err)
	}
}

// listEntities: Kennungen je Nachrichtentyp und Schlüssel je Kennung.
func listEntities(t *testing.T, c *esphomeapi.Client) (map[uint16][]string, map[string]uint32) {
	c.Send(&esphomeapi.ListEntitiesRequest{})
	ids, keys := map[uint16][]string{}, map[string]uint32{}
	for {
		typ, b, err := c.Recv(5 * time.Second)
		if err != nil {
			t.Fatal(err)
		}
		if typ == 19 {
			return ids, keys
		}
		var e struct {
			ObjectID string `pb:"1"`
			Key      uint32 `pb:"2,fixed"`
		}
		esphomeapi.Unmarshal(b, &e)
		ids[typ] = append(ids[typ], e.ObjectID)
		keys[e.ObjectID] = e.Key
	}
}

// waitFor: bis cond gilt. Die Frist begrenzt nur den Fehlerfall; gewartet wird auf den Zustand, nicht auf die Uhr
// (auf einem ausgelasteten Rechner dauert ein Schritt länger).
func waitFor(cond func() bool) bool {
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if cond() {
			return true
		}
	}
	return cond()
}

func TestESPHomeEntitiesAndCommands(t *testing.T) {
	ta, s := esphomeSetup(t, "")
	c := esphomeDial(t, s)
	c.Send(&esphomeapi.DeviceInfoRequest{})
	var di esphomeapi.DeviceInfoResponse
	esphomeapi.Unmarshal(expectMsg(t, c, 10), &di)
	if di.FriendlyName != "Test" || di.MACAddress != "02:00:00:00:00:01" ||
		di.VoiceAssistantFeatureFlags&esphomeapi.VoiceFeatureAPIAudio == 0 || !di.APIEncryptionSupported {
		t.Fatalf("%+v", di)
	}
	ids, keys := listEntities(t, c)
	want := map[uint16][]string{63: {"speaker"}, 52: {"radio_station"}, 17: {"mute"}, 15: {"light_ring"},
		16: {"wifi_signal", "soc_temperature"}, 18: {"active_source", "next_alarm"},
		61: {"briefing", "stop_all", "chime", "listen", "restart"}}
	for typ, w := range want {
		for _, id := range w {
			if !slices.Contains(ids[typ], id) {
				t.Errorf("Entität %s (Typ %d) fehlt: %v", id, typ, ids)
			}
		}
	}
	c.Send(&esphomeapi.SubscribeStatesRequest{})
	var mp esphomeapi.MediaPlayerStateResponse
	esphomeapi.Unmarshal(expectMsg(t, c, 64), &mp)
	if mp.Volume < 0.29 || mp.Volume > 0.31 {
		t.Fatalf("Lautstärke %v", mp.Volume)
	}
	esphomeCommands(t, ta, c, keys)
}

// esphomeCommands: Lautstärke, Mikrofon, Leuchtring; die Änderung kommt als Zustand zurück.
func esphomeCommands(t *testing.T, ta *testApp, c *esphomeapi.Client, keys map[string]uint32) {
	c.Send(&esphomeapi.MediaPlayerCommandRequest{Key: keys["speaker"], HasVolume: true, Volume: 0.55})
	c.Send(&esphomeapi.SwitchCommandRequest{Key: keys["mute"], State: true})
	c.Send(&esphomeapi.LightCommandRequest{Key: keys["light_ring"], HasState: true, State: true, HasRGB: true, Red: 1,
		Green: 0.5, Blue: 0, HasBrightness: true, Brightness: 0.4, HasEffect: true, Effect: "Pulse"})
	ok := waitFor(func() bool {
		v, _, _ := ta.vol.Get()
		set := ta.st.Snapshot()
		return v == 55 && set.Voice.Muted && set.Viz.Mode == "pulse" && set.Viz.Color == "custom" &&
			set.Viz.RGB == [3]int{255, 128, 0} && set.Viz.Brightness == 40
	})
	if !ok {
		t.Fatalf("Befehle nicht angekommen: %+v, %+v", ta.st.Snapshot().Voice, ta.st.Snapshot().Viz)
	}
	// Zustandsänderung kommt von selbst (expectMsg scheitert, wenn sie ausbleibt)
	var sw esphomeapi.SwitchStateResponse
	for sw.Key != keys["mute"] || !sw.State {
		esphomeapi.Unmarshal(expectMsg(t, c, 26), &sw)
	}
	c.Send(&esphomeapi.LightCommandRequest{Key: keys["light_ring"], HasState: true, State: false})
	if !waitFor(func() bool { return ta.st.Snapshot().Viz.Mode == "off" }) {
		t.Fatal("Ring nicht aus")
	}
}

// Medien von Home Assistant spielt der Player über stdin (PlayFetched), Durchsagen ebenso; nie mit Adresse in gst.
func TestESPHomeMediaAndAnnounce(t *testing.T) {
	ta, s := esphomeSetup(t, "")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "x") }))
	defer srv.Close()
	got := make(chan string, 4)
	ta.ann.pl.gstIn = func(sink string) *exec.Cmd {
		got <- "announce:" + sink
		return exec.Command("sh", "-c", "cat >/dev/null; echo 'Got EOS'")
	}
	ta.ann.pl.gst = func(url, sink string) *exec.Cmd { t.Error("Durchsage mit Adresse in gst"); return exec.Command("true") }
	c := esphomeDial(t, s)
	c.Send(&esphomeapi.ListEntitiesRequest{})
	expectMsg(t, c, 19)
	key := esphomeKey("speaker")
	c.Send(&esphomeapi.MediaPlayerCommandRequest{Key: key, HasMediaURL: true, MediaURL: srv.URL + "/lied.flac"})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && ta.pl.lastFetched() == "" {
		time.Sleep(20 * time.Millisecond)
	}
	if ta.pl.lastFetched() != srv.URL+"/lied.flac" {
		t.Fatalf("Medien: %q", ta.pl.lastFetched())
	}
	c.Send(&esphomeapi.MediaPlayerCommandRequest{Key: key, HasMediaURL: true, MediaURL: "file:///etc/passwd"})
	c.Send(&esphomeapi.SubscribeVoiceAssistantRequest{Subscribe: true, Flags: esphomeapi.VoiceSubscribeAPIAudio})
	c.Send(&esphomeapi.VoiceAssistantAnnounceRequest{MediaID: srv.URL + "/ding.flac", Text: "Hallo"})
	var fin esphomeapi.VoiceAssistantAnnounceFinished
	esphomeapi.Unmarshal(expectMsg(t, c, 120), &fin)
	if !fin.Success {
		t.Fatal("Durchsage nicht gespielt")
	}
	select {
	case g := <-got:
		if g != "announce:null" {
			t.Fatal(g)
		}
	default:
		t.Fatal("Durchsage nicht über stdin gespielt")
	}
	if ta.pl.lastFetched() != srv.URL+"/lied.flac" {
		t.Fatalf("file:// angenommen: %q", ta.pl.lastFetched())
	}
}

// Sprachassistent: Vor dem Aktivierungswort geht kein Ton an Home Assistant. Danach: Anfrage mit dem Wort, Ton bis zum
// Ende der Spracherkennung, die Antwort (Adresse) über stdin, danach wieder nur auf dem Gerät.
// micWithJarvis: Rohdaten fürs Test-Mikrofon: 1 s Ruhe, "Hey Jarvis", 0,5 s Ruhe.
func micWithJarvis(t *testing.T) string {
	wav, err := os.ReadFile("../wakeword/testdata/hey_jarvis_1.wav")
	if err != nil {
		t.Fatal(err)
	}
	pcm := filepath.Join(t.TempDir(), "mic.raw")
	os.WriteFile(pcm, append(append(make([]byte, 32000), wav[44:]...), make([]byte, 16000)...), 0o644)
	return pcm
}

// awaitRequest: bis zur Anfrage des Lautsprechers darf kein Ton kommen.
func awaitRequest(t *testing.T, c *esphomeapi.Client) esphomeapi.VoiceAssistantRequest {
	var req esphomeapi.VoiceAssistantRequest
	deadline := time.Now().Add(8 * time.Second)
	for {
		typ, b, err := c.Recv(time.Until(deadline))
		if err != nil {
			t.Fatalf("keine Anfrage nach dem Aktivierungswort: %v", err)
		}
		if typ == 106 {
			t.Fatal("Ton an Home Assistant vor dem Aktivierungswort")
		}
		if typ == 90 {
			esphomeapi.Unmarshal(b, &req)
			return req
		}
	}
}

func checkVoiceConfig(t *testing.T, c *esphomeapi.Client) {
	c.Send(&esphomeapi.VoiceAssistantConfigurationRequest{})
	var cfg esphomeapi.VoiceAssistantConfigurationResponse
	esphomeapi.Unmarshal(expectMsg(t, c, 122), &cfg)
	if len(cfg.AvailableWakeWords) != 2 || cfg.AvailableWakeWords[0].WakeWord != "Hey Jarvis" ||
		!slices.Equal(cfg.ActiveWakeWords, []string{"hey_jarvis"}) {
		t.Fatalf("Konfiguration: %+v", cfg)
	}
}

// Sprachassistent: Vor dem Aktivierungswort geht kein Ton an Home Assistant. Danach: Anfrage mit dem Wort, Ton bis zum
// Ende der Spracherkennung, die Antwort (Adresse) über stdin, danach wieder nur auf dem Gerät.
func TestESPHomeVoicePipeline(t *testing.T) {
	ta, s := esphomeSetup(t, "cat "+micWithJarvis(t)+"; while :; do head -c 2048 /dev/zero; sleep 0.02; done")
	answer := make(chan bool, 1)
	s.tts.gstIn = func(sink string) *exec.Cmd {
		answer <- sink == "afterparty_announce"
		return exec.Command("sh", "-c", "cat >/dev/null; echo 'Got EOS'")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "tts") }))
	defer srv.Close()
	c := esphomeDial(t, s)
	checkVoiceConfig(t, c)
	c.Send(&esphomeapi.SubscribeVoiceAssistantRequest{Subscribe: true, Flags: esphomeapi.VoiceSubscribeAPIAudio})
	req := awaitRequest(t, c)
	if !req.Start || req.WakeWordPhrase != "Hey Jarvis" || req.AudioSettings == nil || req.AudioSettings.VolumeMultiplier != 1 {
		t.Fatalf("Anfrage: %+v", req)
	}
	c.Send(&esphomeapi.VoiceAssistantResponse{})
	expectMsg(t, c, 106)
	c.Send(&esphomeapi.VoiceAssistantEventResponse{EventType: esphomeapi.VoiceEventRunStart})
	c.Send(&esphomeapi.VoiceAssistantEventResponse{EventType: esphomeapi.VoiceEventSTTEnd,
		Data: []esphomeapi.VoiceAssistantEventData{{Name: "text", Value: "wie spät ist es"}}})
	if !waitFor(func() bool { st := ta.voice.Status(); return !st.Streaming && st.LastHeard == "wie spät ist es" }) {
		t.Fatalf("nach dem Text: %+v", ta.voice.Status())
	}
	c.Send(&esphomeapi.VoiceAssistantEventResponse{EventType: esphomeapi.VoiceEventTTSEnd,
		Data: []esphomeapi.VoiceAssistantEventData{{Name: "url", Value: srv.URL + "/antwort.flac"}}})
	c.Send(&esphomeapi.VoiceAssistantEventResponse{EventType: esphomeapi.VoiceEventRunEnd})
	select {
	case ok := <-answer:
		if !ok {
			t.Fatal("Antwort auf dem falschen Gerät")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Antwort nicht gespielt")
	}
	if !waitFor(func() bool { st := ta.voice.Status(); return st.State == "idle" && !st.Streaming && st.Local }) {
		t.Fatalf("danach: %+v", ta.voice.Status())
	}
	// Aktivierungswort umstellen: über die Konfiguration von Home Assistant
	c.Send(&esphomeapi.VoiceAssistantSetConfiguration{ActiveWakeWords: []string{"okay_nabu"}})
	if !waitFor(func() bool { return ta.st.Snapshot().Voice.WakeWord == "okay_nabu" }) {
		t.Fatalf("Aktivierungswort %q", ta.st.Snapshot().Voice.WakeWord)
	}
}

// Timer per Sprache: werden eigene Timer, die klingeln.
func TestESPHomeTimers(t *testing.T) {
	ta, s := esphomeSetup(t, "")
	c := esphomeDial(t, s)
	c.Send(&esphomeapi.VoiceAssistantTimerEventResponse{EventType: esphomeapi.TimerStarted, TimerID: "t1", Name: "Tee",
		TotalSeconds: 300, SecondsLeft: 300, IsActive: true})
	time.Sleep(200 * time.Millisecond)
	tm := ta.st.Snapshot().Timers
	if len(tm) != 1 || tm[0].Voice != "t1" || tm[0].Name != "Tee" {
		t.Fatalf("%+v", tm)
	}
	c.Send(&esphomeapi.VoiceAssistantTimerEventResponse{EventType: esphomeapi.TimerCancelled, TimerID: "t1"})
	time.Sleep(200 * time.Millisecond)
	if tm := ta.st.Snapshot().Timers; len(tm) != 0 {
		t.Fatalf("%+v", tm)
	}
}

// Mit aioesphomeapi (Client von Home Assistant), wenn ESPHOME_PY gesetzt ist (tests/esphome/run.sh).
func TestESPHomeWithAioesphomeapi(t *testing.T) {
	py := os.Getenv("ESPHOME_PY")
	if py == "" {
		t.Skip("ESPHOME_PY nicht gesetzt (tests/esphome/run.sh)")
	}
	ta, s := esphomeSetup(t, "sleep 2; cat "+micWithJarvis(t)+"; while :; do head -c 2048 /dev/zero; sleep 0.02; done")
	s.tts.gstIn = func(string) *exec.Cmd { return exec.Command("sh", "-c", "cat >/dev/null; echo 'Got EOS'") }
	ta.ann.pl.gstIn = s.tts.gstIn
	ta.cfg.Set(map[string]string{"SENDSPIN_SERVER": "ma.local:8927"})
	sendspinFake(t, s, "client_id=test-client-id\n", "test-token\n", nil)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "tts") }))
	defer srv.Close()
	host, port, _ := net.SplitHostPort(s.Addr())
	out, err := exec.Command(py, "../../tests/esphome/device_client.py", host, port,
		base64.StdEncoding.EncodeToString(s.Key()), srv.URL+"/antwort.flac").CombinedOutput()
	t.Logf("%s", out)
	if err != nil {
		t.Fatal(err)
	}
	if v, _, _ := ta.vol.Get(); v != 42 {
		t.Fatalf("Lautstärke %d", v)
	}
}

// API-Schlüssel gelten neben ESPHome (Skripte, andere Lautsprecher, Prometheus); der Schlüssel der ESPHome-API und die
// Anbindung nur mit Sitzung.
func TestAPIKeysWithESPHome(t *testing.T) {
	ta := newTestApp(t, "2026-10-05 07:00:00")
	ts := loadTokens(filepath.Join(t.TempDir(), "tokens.json"))
	full, _, _ := ts.Create("Skript", "full")
	w := &webServer{app: ta.app, login: newLoginState(hashPassword("geheim1")), tokens: ts}
	srv := httptest.NewServer(w.auth(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) { rw.Write([]byte("ok")) })))
	defer srv.Close()
	get := func(path string) int {
		req, _ := http.NewRequest("GET", srv.URL+path, nil)
		req.Header.Set("Authorization", "Bearer "+full)
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		return r.StatusCode
	}
	ta.st.Update(func(s *Settings) { s.HA.Link = "esphome" })
	if c := get("/api/status"); c != 200 {
		t.Fatalf("API-Schlüssel neben ESPHome: %d", c)
	}
	for _, p := range []string{"/api/esphome/key", "/api/settings/haLink"} {
		if c := get(p); c != 403 {
			t.Errorf("%s mit API-Schlüssel: %d", p, c)
		}
	}
}

// Anbindung: nur esphome; "legacy" eine Version lang angenommen und als esphome gespeichert. Ein Speichern der
// Home-Assistant-Einstellungen ohne Anbindung lässt esphome stehen.
func TestHALinkSetting(t *testing.T) {
	if (&haLinkReq{Link: "mqtt"}).check() == nil || (&haLinkReq{}).check() == nil {
		t.Fatal("ungültige Anbindung angenommen")
	}
	for _, l := range []string{"legacy", "esphome"} {
		ta := newTestApp(t, "2026-10-05 07:00:00")
		req := httptest.NewRequest("PUT", "/api/settings/haLink", strings.NewReader(`{"link":"`+l+`"}`))
		if err := (&webServer{app: ta.app}).putSettings("haLink", req); err != nil || ta.st.Snapshot().HA.Link != "esphome" {
			t.Fatalf("%s: %v, gespeichert %q", l, err, ta.st.Snapshot().HA.Link)
		}
	}
	h := HASettings{URL: "http://192.168.1.10:8123", Link: "esphome"}
	if h.check() != nil {
		t.Fatal(h)
	}
	h.Link = "x"
	if h.check() == nil {
		t.Fatal("ungültige Anbindung angenommen")
	}
	ta := newTestApp(t, "2026-10-05 07:00:00")
	ta.st.Update(func(s *Settings) { s.HA.Link = "esphome" })
	req := httptest.NewRequest("PUT", "/api/settings/homeAssistant", strings.NewReader(`{"url":"http://192.168.1.10:8123"}`))
	if err := putHASettings(&webServer{app: ta.app}, req); err != nil {
		t.Fatal(err)
	}
	if l := ta.st.Snapshot().HA.Link; l != "esphome" {
		t.Fatalf("Anbindung verloren: %q", l)
	}
}

// Gerätename für ESPHome: aus den letzten sechs Stellen der MAC, für alle Lautsprecher mit dem neuen Namen
func TestESPHomeNodeName(t *testing.T) {
	s := &esphomeSvc{mac: "aa:bb:cc:dd:ee:01"}
	if n := s.node(); n != "afterparty-ddee01" {
		t.Fatal(n)
	}
}
