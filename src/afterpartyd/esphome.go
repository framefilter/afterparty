package main

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"afterparty/esphomeapi"
)

// ESPHome-API: Home Assistant bindet den Lautsprecher über seine Integration ESPHome ein, wie seine anderen
// Sprachgeräte (Einstellung HA.Link = "esphome"). Das ersetzt die Afterparty-Integration (API-Schlüssel) und den
// Wyoming-Satelliten; beide sind dann aus.
//
// Sicherheit:
//   - nur verschlüsselt (Noise, esphomeapi); der Schlüssel entsteht auf dem Gerät (esphome.key, 0600) und ist nur in
//     einer angemeldeten Sitzung zu sehen (/api/esphome/key), nie mit API-Schlüssel und nie im Protokoll;
//   - davor dieselben erlaubten Adressen wie für den Sprachassistenten (nur IP-Adressen, voice_allow.go); ohne sie
//     bleibt der Port zu;
//   - Adressen von Home Assistant (Medien, Durchsagen, Antworten) lädt afterpartyd selbst (PlayFetched): Sie
//     erreichen weder eine Shell noch eine Pipeline-Beschreibung von gst-launch.

const esphomePort = 6053

var esphomeKeyFile = filepath.Join(dataDir, "esphome.key")

type esphomeSvc struct {
	a       *app
	applyMu sync.Mutex
	mu      sync.Mutex
	srv     *esphomeapi.Server
	ln      net.Listener
	key     []byte
	flags   uint32 // Sprachfunktionen, die Home Assistant beim Verbinden gelesen hat
	errText string
	errEn   string
	stopC   chan struct{}
	doneC   chan struct{} // watch ist beendet
	kickC   chan struct{}
	sent    map[uint32][]byte // zuletzt geschickte Zustände je Entität
	sentAt  map[uint32]time.Time
	listSig string // Entitätenliste, die Home Assistant kennt
	unzc    func()
	media   mediaState
	voice   espVoice
	ext     wakeExt   // Aktivierungswörter aus Home Assistant (esphome_wake.go)
	tsync   timerSync // Abgleich der Timer nach einer Trennung (esphome_timers.go)
	tts     *player   // Antworten des Sprachassistenten (Gerät afterparty_announce)
	boot    time.Time // Start des Geräts (Sensor last_boot), unter mu

	// austauschbar für Tests
	addr string                                           // Adresse des Listeners
	mac  string                                           // MAC (aa:bb:cc:dd:ee:ff)
	zc   func(node string, port int, txt []string) func() // mDNS-Anmeldung, liefert die Abmeldung
	// sendspin-cli: Programm ("" = sendspinCLI) und Befehl über den Steuer-Socket (nil: runSendspinCtl); unter mu
	sendspinBin string
	sendspinRun func(cmd string) ([]byte, error)
}

func newESPHome(a *app) *esphomeSvc {
	return &esphomeSvc{a: a, addr: fmt.Sprintf(":%d", esphomePort), mac: deviceMAC(), kickC: make(chan struct{}, 1),
		tts: newPlayer(map[string]string{"": "afterparty_announce"})}
}

// deviceMAC: MAC der WLAN-Schnittstelle, sonst der ersten mit Hardware-Adresse. Home Assistant erkennt das Gerät daran
// wieder.
func deviceMAC() string {
	if b, err := os.ReadFile("/sys/class/net/" + hw.WifiIface + "/address"); err == nil && len(bytes.TrimSpace(b)) == 17 {
		return strings.ToLower(string(bytes.TrimSpace(b)))
	}
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if i.Flags&net.FlagLoopback == 0 && len(i.HardwareAddr) == 6 {
			return i.HardwareAddr.String()
		}
	}
	return "02:00:00:00:00:01"
}

// node: fester Gerätename für ESPHome (Home Assistant prüft ihn bei jeder Verbindung); der Anzeigename ist DEVICE_NAME.
func (s *esphomeSvc) node() string {
	hex := strings.ReplaceAll(s.mac, ":", "")
	return "afterparty-" + hex[len(hex)-6:]
}

// running: die API lauscht.
func (s *esphomeSvc) running() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ln != nil
}

// Addr: Adresse des Listeners ("" = aus).
func (s *esphomeSvc) Addr() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ln == nil {
		return ""
	}
	return s.ln.Addr().String()
}

// Key: der Schlüssel (32 Byte; nil, solange die API nie lief).
func (s *esphomeSvc) Key() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.key
}

// Apply startet oder stoppt die API nach den Einstellungen (Anbindung, erlaubte Adressen, Sprachassistent).
func (s *esphomeSvc) Apply() {
	s.applyMu.Lock()
	defer s.applyMu.Unlock()
	_, link := s.a.st.VoiceLink()
	on := link == "esphome"
	allow := s.a.voice != nil && len(s.a.voice.allowList()) > 0
	flags := s.voiceFlags()
	s.mu.Lock()
	running, reconnect := s.ln != nil, s.ln != nil && flags != s.flags
	s.flags = flags
	s.mu.Unlock()
	switch {
	case running && !(on && allow):
		s.stop()
	case on && allow && !running:
		if err := s.start(); err != nil {
			s.setErr(err)
		}
	case reconnect:
		s.srv.CloseAll() // Home Assistant liest die Sprachfunktionen beim Verbinden neu
	}
	if on && !allow {
		s.setErr(uiErrorf("ESPHome needs Home Assistant's address: enter it as allowed address, or set the Home Assistant URL",
			"ESPHome braucht die Adresse von Home Assistant: als erlaubte Adresse eintragen oder die URL von Home Assistant setzen"))
	} else if !on {
		s.setErr(nil)
	}
	s.a.writePorts()
}

func (s *esphomeSvc) start() error {
	key, err := loadESPHomeKey(esphomeKeyFile)
	if err != nil {
		return err
	}
	srv, err := esphomeapi.NewServer(s.node(), strings.ReplaceAll(s.mac, ":", ""), key, s)
	if err != nil {
		return err
	}
	srv.Allow = s.allowed
	ln, err := net.Listen("tcp", s.addr)
	if err != nil {
		return uiErrorf("ESPHome port %d: %v", "ESPHome-Port %d: %v", esphomePort, err)
	}
	stop, done := make(chan struct{}), make(chan struct{})
	s.mu.Lock()
	s.srv, s.ln, s.key, s.stopC, s.doneC, s.sent, s.listSig = srv, ln, key, stop, done, map[uint32][]byte{}, s.entitySig()
	s.errText, s.errEn = "", ""
	if s.zc != nil {
		s.unzc = s.zc(s.node(), esphomePort, s.txt())
	}
	s.mu.Unlock()
	logf("ESPHome API: waiting for Home Assistant (port %d, encrypted)", esphomePort)
	go srv.Serve(ln)
	go s.watch(stop, done)
	return nil
}

func (s *esphomeSvc) stop() {
	s.mu.Lock()
	srv, ln, stop, done, unzc := s.srv, s.ln, s.stopC, s.doneC, s.unzc
	s.srv, s.ln, s.stopC, s.doneC, s.unzc = nil, nil, nil, nil, nil
	s.mu.Unlock()
	if ln == nil {
		return
	}
	ln.Close()
	close(stop)
	<-done
	srv.CloseAll()
	if unzc != nil {
		unzc()
	}
	s.voiceClosed(nil)
	logf("ESPHome API: off")
}

// txt: Angaben für mDNS (_esphomelib._tcp), ohne Geheimnisse: Home Assistant erkennt daran Gerät und Verschlüsselung.
func (s *esphomeSvc) txt() []string {
	return []string{"friendly_name=" + s.a.cfg.Get("DEVICE_NAME", hw.DefaultName), "version=" + s.a.version,
		"mac=" + strings.ReplaceAll(s.mac, ":", ""), "platform=" + hw.ID, "board=" + hw.Model, "network=wifi",
		"api_encryption=Noise_NNpsk0_25519_ChaChaPoly_SHA256"}
}

func (s *esphomeSvc) allowed(ip netip.Addr) bool {
	return s.a.voice != nil && slices.Contains(s.a.voice.allowList(), ip.Unmap())
}

func (s *esphomeSvc) setErr(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err == nil {
		s.errText, s.errEn = "", ""
		return
	}
	if s.errText != err.Error() {
		logf("ESPHome API: %v", err)
	}
	s.errText, s.errEn = err.Error(), english(err)
}

type esphomeStatus struct {
	On        bool   `json:"on"`
	Connected bool   `json:"connected"`
	Port      int    `json:"port"`
	Node      string `json:"node"`
	Error     string `json:"error,omitempty"`
	ErrorEn   string `json:"errorEn,omitempty"`
}

func (s *esphomeSvc) Status() esphomeStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := esphomeStatus{On: s.ln != nil, Port: esphomePort, Node: s.node(), Error: s.errText, ErrorEn: s.errEn}
	if s.srv != nil {
		st.Connected = len(s.srv.Conns()) > 0
	}
	return st
}

// loadESPHomeKey liest den Schlüssel (Base64, 32 Byte) oder legt einen neuen an (nur für den Besitzer lesbar).
func loadESPHomeKey(path string) ([]byte, error) {
	if b, err := os.ReadFile(path); err == nil {
		k, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(b)))
		if err == nil && len(k) == 32 {
			return k, nil
		}
		logf("ESPHome API: key file unusable, creating a new key")
	}
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		return nil, err
	}
	if err := writePrivate(path, []byte(base64.StdEncoding.EncodeToString(k)+"\n")); err != nil {
		return nil, uiErrorf("ESPHome key not saved: %v", "ESPHome-Schlüssel nicht gespeichert: %v", err)
	}
	return k, nil
}

// ---- Handler für esphomeapi ----

func (s *esphomeSvc) DeviceInfo() esphomeapi.DeviceInfoResponse {
	return esphomeapi.DeviceInfoResponse{Name: s.node(), FriendlyName: s.a.cfg.Get("DEVICE_NAME", hw.DefaultName),
		MACAddress: strings.ToUpper(s.mac), ESPHomeVersion: s.a.version, Model: hw.Model, Manufacturer: hw.Manufacturer,
		SuggestedArea: s.a.st.Voice().Area, VoiceAssistantFeatureFlags: s.voiceFlags()}
}

// voiceFlags: Sprachfunktionen, solange der Sprachassistent eingerichtet ist (Mikrofon, erlaubte Adresse).
func (s *esphomeSvc) voiceFlags() uint32 {
	if s.a.voice == nil || !s.a.voice.ready(s.a.voice.settings()) {
		return 0
	}
	return esphomeapi.VoiceFeatureVoiceAssistant | esphomeapi.VoiceFeatureAPIAudio | esphomeapi.VoiceFeatureTimers |
		esphomeapi.VoiceFeatureAnnounce | esphomeapi.VoiceFeatureStartConversation
}

func (s *esphomeSvc) Entities() []esphomeapi.Message {
	var out []esphomeapi.Message
	for _, e := range s.entities() {
		out = append(out, e.info)
	}
	return out
}

// States: Home Assistant abonniert die Zustände (nach dem Verbinden); dabei auch nach Updates fragen (nur hier: das
// Melden alle 30 s nimmt stateList).
func (s *esphomeSvc) States() []esphomeapi.Message {
	if s.a.updates != nil {
		s.a.updates.Trigger()
	}
	return s.stateList()
}

func (s *esphomeSvc) stateList() []esphomeapi.Message {
	var out []esphomeapi.Message
	for _, e := range s.entities() {
		if e.state != nil {
			out = append(out, e.state())
		}
	}
	return out
}

func (s *esphomeSvc) Handle(c *esphomeapi.Conn, m esphomeapi.Message) {
	switch m := m.(type) {
	case *esphomeapi.SubscribeHomeAssistantStatesRequest:
		s.subscribeHAStates(c)
		return
	case *esphomeapi.HomeAssistantStateResponse:
		s.haState(c, m)
		return
	}
	if s.voiceMessage(c, m) {
		return
	}
	s.command(m)
	s.kick()
}

func (s *esphomeSvc) Closed(c *esphomeapi.Conn) {
	s.timerSyncClosed(c)
	s.voiceClosed(c)
}

// ---- Zustände an Home Assistant ----

// sensorDeadband: Messwerte, die erst ab dieser Änderung (oder nach sensorMaxAge) neu gemeldet werden; jede Meldung
// landet in der Datenbank von Home Assistant. Das WLAN-Signal schwankt sonst bei jeder Prüfung um 1-2 dB.
var sensorDeadband = map[uint32]float32{esphomeKey("wifi_signal"): 3, esphomeKey("wifi_loss"): 5}

const sensorMaxAge = 5 * time.Minute

// changedStates: Zustände, die seit der letzten Meldung anders sind (Messwerte mit Totband), und ob sich die Liste der
// Entitäten geändert hat. Merkt sich das Gemeldete.
func (s *esphomeSvc) changedStates() (changed []esphomeapi.Message, relist bool) {
	sig := s.entitySig()
	states := s.stateList()
	now := s.a.clock()
	s.mu.Lock()
	defer s.mu.Unlock()
	relist = sig != s.listSig
	s.listSig = sig
	if s.sent == nil {
		s.sent = map[uint32][]byte{}
	}
	if s.sentAt == nil {
		s.sentAt = map[uint32]time.Time{}
	}
	for _, m := range states {
		b := esphomeapi.Marshal(m)
		k := stateKey(m)
		if bytes.Equal(s.sent[k], b) || s.withinDeadband(m, k, now) {
			continue
		}
		s.sent[k], s.sentAt[k] = b, now
		changed = append(changed, m)
	}
	return changed, relist
}

// withinDeadband: Messwert mit Totband, kaum verändert und noch keine sensorMaxAge alt gemeldet.
func (s *esphomeSvc) withinDeadband(m esphomeapi.Message, k uint32, now time.Time) bool {
	st, ok := m.(*esphomeapi.SensorStateResponse)
	band := sensorDeadband[k]
	if !ok || band == 0 || s.sent[k] == nil || now.Sub(s.sentAt[k]) >= sensorMaxAge {
		return false
	}
	var last esphomeapi.SensorStateResponse
	if esphomeapi.Unmarshal(s.sent[k], &last) != nil || last.MissingState != st.MissingState {
		return false
	}
	d := st.State - last.State
	return d < band && d > -band
}

func (s *esphomeSvc) kick() {
	select {
	case s.kickC <- struct{}{}:
	default:
	}
}

// watch schickt geänderte Zustände (nach Ereignissen, sonst alle 30 s für Sensoren). Ändert sich die Liste der
// Entitäten (Radiosender), trennt es: Home Assistant liest sie beim Verbinden neu.
func (s *esphomeSvc) watch(stop, done chan struct{}) {
	defer close(done)
	unlisten := s.a.Listen(func(kind string, data map[string]any) {
		if kind == "button" {
			s.buttonEvent(data)
		}
		s.kick()
	})
	defer unlisten()
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-s.kickC:
			time.Sleep(100 * time.Millisecond) // Ereignisse sammeln
		case <-t.C:
		}
		s.pushStates()
	}
}

func (s *esphomeSvc) pushStates() {
	changed, relist := s.changedStates()
	s.mu.Lock()
	srv := s.srv
	s.mu.Unlock()
	if srv == nil {
		return
	}
	if relist {
		logf("ESPHome API: entities changed, Home Assistant reconnects")
		srv.CloseAll()
		return
	}
	if len(changed) > 0 {
		srv.Broadcast("states", changed...)
	}
}

// stateKey: Schlüssel der Entität einer Zustandsnachricht (Feld 1 aller …StateResponse).
func stateKey(m esphomeapi.Message) uint32 {
	var k struct {
		Key uint32 `pb:"1,fixed"`
	}
	esphomeapi.Unmarshal(esphomeapi.Marshal(m), &k)
	return k.Key
}

// entitySig: Fingerabdruck der Entitätenliste.
func (s *esphomeSvc) entitySig() string {
	var b bytes.Buffer
	for _, m := range s.Entities() {
		fmt.Fprintf(&b, "%d:%x;", m.ID(), esphomeapi.Marshal(m))
	}
	return b.String()
}

// esphomeLink: Home Assistant ist über die ESPHome-API angebunden.
func (a *app) esphomeLink() bool {
	if a == nil || a.st == nil {
		return false
	}
	_, link := a.st.VoiceLink()
	return link == "esphome"
}

// esphomeKeyInfo: was Home Assistant zum Hinzufügen braucht (nur für eine angemeldete Sitzung, sessionOnlyPaths).
// Der Schlüssel entsteht beim ersten Abruf, falls die API noch nie lief.
func (a *app) esphomeKeyInfo() (any, error) {
	if a.esphome == nil {
		return nil, uiErrorf("ESPHome API not available", "ESPHome-API nicht verfügbar")
	}
	key, err := loadESPHomeKey(esphomeKeyFile)
	if err != nil {
		return nil, err
	}
	return map[string]any{"key": base64.StdEncoding.EncodeToString(key), "node": a.esphome.node(), "port": esphomePort}, nil
}
