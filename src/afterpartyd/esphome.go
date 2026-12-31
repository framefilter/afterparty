package main

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"afterparty/esphomeapi"
)

// ESPHome-API: Home Assistant bindet den Lautsprecher über seine Integration ESPHome ein, wie seine anderen
// Sprachgeräte. Das ist der Weg, ihn mit Home Assistant zu verbinden.
//
// Sicherheit:
//   - ein neuer Lautsprecher hat keinen Schlüssel und lässt sich nur koppeln (esphomeapi/pairing.go), wie jedes
//     ESPHome-Gerät: Home Assistant entdeckt ihn und gibt ihm beim Hinzufügen einen Schlüssel (esphome.key, 0600);
//   - danach nur verschlüsselt (Noise) mit diesem Schlüssel; er ist nur in einer angemeldeten Sitzung zu sehen
//     (/api/esphome/key), nie mit API-Schlüssel und nie im Protokoll;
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
	errText string
	errEn   string
	stopC   chan struct{}
	doneC   chan struct{} // watch ist beendet
	kickC   chan struct{}
	sent    map[uint32][]byte // zuletzt geschickte Zustände je Entität
	sentAt  map[uint32]time.Time
	listSig string // Entitätenliste, die Home Assistant kennt
	unzc    func()
	name    string                             // zuletzt gemeldeter Name
	logs    map[*esphomeapi.Conn]chan struct{} // connections that get the log (esphome_logs.go), under mu
	earlier bool                               // earlier kernel messages were handed on (once), under mu
	started time.Time                          // für volUnknownWait
	zcMu    sync.Mutex                         // Anmeldung im Netz nacheinander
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
	return &esphomeSvc{a: a, addr: fmt.Sprintf(":%d", esphomePort), mac: deviceMAC(), kickC: make(chan struct{}, 1), started: time.Now(),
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

// Key: der Schlüssel (32 Byte); nil: noch nicht in Home Assistant hinzugefügt.
func (s *esphomeSvc) Key() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.key
}

// homeAssistantOff: der Lautsprecher wird ohne Home Assistant benutzt (install.sh --solo oder die Weboberfläche).
func homeAssistantOff(cfg *shellConfig) bool { return cfg.Get("HOME_ASSISTANT", "") == "off" }

// Apply startet die API, falls sie noch nicht läuft, oder beendet sie ohne Home Assistant.
func (s *esphomeSvc) Apply() {
	s.applyMu.Lock()
	defer s.applyMu.Unlock()
	s.mu.Lock()
	running := s.ln != nil
	s.mu.Unlock()
	switch {
	case homeAssistantOff(s.a.cfg):
		s.stop()
		s.setErr(nil)
	case !running:
		if err := s.start(); err != nil {
			s.setErr(err)
		}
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
	srv.SaveKey = s.saveKey
	ln, err := net.Listen("tcp", s.addr)
	if err != nil {
		return uiErrorf("ESPHome port %d: %v", "ESPHome-Port %d: %v", esphomePort, err)
	}
	stop, done := make(chan struct{}), make(chan struct{})
	s.mu.Lock()
	s.srv, s.ln, s.key, s.stopC, s.doneC, s.sent, s.listSig = srv, ln, key, stop, done, map[uint32][]byte{}, s.entitySig()
	s.errText, s.errEn = "", ""
	s.mu.Unlock()
	s.advertise()
	if key == nil {
		logf("ESPHome API: ready to be added in Home Assistant (port %d)", esphomePort)
	} else {
		logf("ESPHome API: waiting for Home Assistant (port %d, encrypted)", esphomePort)
	}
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

// txt: Angaben für mDNS (_esphomelib._tcp), ohne Geheimnisse: Home Assistant erkennt daran das Gerät und ob es schon
// einen Schlüssel hat; ohne bietet es an, ihn hinzuzufügen, und fragt nach keinem.
func (s *esphomeSvc) txt(paired bool) []string {
	const noise = "Noise_NNpsk0_25519_ChaChaPoly_SHA256"
	t := []string{"friendly_name=" + s.a.cfg.Get("DEVICE_NAME", hw.DefaultName), "version=" + s.a.version,
		"mac=" + strings.ReplaceAll(s.mac, ":", ""), "platform=" + hw.ID, "board=" + hw.Model, "network=wifi"}
	if paired {
		return append(t, "api_encryption="+noise)
	}
	return append(t, "api_encryption_supported="+noise, "api_provisioning=zero-psk")
}

// advertise meldet den Lautsprecher im Netz an (mDNS), nach einem Schlüsselwechsel neu.
func (s *esphomeSvc) advertise() {
	s.zcMu.Lock()
	defer s.zcMu.Unlock()
	s.mu.Lock()
	on, paired, unzc := s.ln != nil, s.key != nil, s.unzc
	s.unzc = nil
	s.mu.Unlock()
	if unzc != nil {
		unzc()
	}
	if !on || s.zc == nil {
		return
	}
	un := s.zc(s.node(), esphomePort, s.txt(paired))
	s.mu.Lock()
	stopped := s.ln == nil
	if !stopped {
		s.unzc = un
	}
	s.mu.Unlock()
	if stopped {
		un()
	}
}

// saveKey: Home Assistant hat dem Lautsprecher seinen Schlüssel gegeben (nil: ihn entfernt).
func (s *esphomeSvc) saveKey(key []byte) error {
	var err error
	if key != nil {
		err = writePrivate(esphomeKeyFile, []byte(base64.StdEncoding.EncodeToString(key)+"\n"))
	} else if err = os.Remove(esphomeKeyFile); os.IsNotExist(err) {
		err = nil
	}
	if err != nil {
		return err
	}
	s.mu.Lock()
	added := s.key == nil && key != nil
	s.key = key
	s.mu.Unlock()
	if added {
		s.voiceOn()
		if s.a.haAdded != nil {
			s.a.haAdded() // before the new client can ask for anything
		}
	}
	go s.advertise()
	s.a.emit("voice", nil)
	return nil
}

// voiceOn: neu hinzugefügt soll der Lautsprecher auf sein Aktivierungswort hören, auch wenn der Sprachassistent aus einer
// Version stammt, in der er erst einzuschalten war. Das Mikrofon stumm zu schalten geht weiter vor.
func (s *esphomeSvc) voiceOn() {
	if v := s.a.st.Voice(); s.a.voice == nil || v.Enabled && v.Mic != "" {
		return
	}
	if err := s.a.st.Update(func(set *Settings) {
		set.Voice.Enabled = true
		if set.Voice.Mic == "" {
			set.Voice.Mic = defaultVoice().Mic
		}
	}); err != nil {
		logf("Voice assistant: switching on failed: %v", err)
		return
	}
	s.a.later(s.a.voice.Apply)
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
	Paired    bool   `json:"paired"`        // in Home Assistant hinzugefügt (hat einen Schlüssel)
	Off       bool   `json:"off,omitempty"` // ohne Home Assistant (HOME_ASSISTANT="off")
	Error     string `json:"error,omitempty"`
	ErrorEn   string `json:"errorEn,omitempty"`
}

func (s *esphomeSvc) Status() esphomeStatus {
	s.mu.Lock()
	st := esphomeStatus{On: s.ln != nil, Paired: s.key != nil, Port: esphomePort, Node: s.node(), Error: s.errText, ErrorEn: s.errEn,
		Off: homeAssistantOff(s.a.cfg)}
	srv := s.srv
	s.mu.Unlock()
	if srv != nil { // without our lock: saveKey takes it while the server holds its own
		st.Connected = len(srv.Conns()) > 0
	}
	return st
}

// loadESPHomeKey liest den Schlüssel (Base64, 32 Byte). nil ohne Fehler: noch keiner (oder eine unbrauchbare Datei),
// der Lautsprecher lässt sich hinzufügen. Lässt sich die Datei nicht lesen, bleibt die API zu, statt offen zu sein.
func loadESPHomeKey(path string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, uiErrorf("ESPHome key not readable: %v", "ESPHome-Schlüssel nicht lesbar: %v", err)
	}
	if k, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(b))); err == nil && len(k) == 32 {
		return k, nil
	}
	logf("ESPHome API: key file unusable, the speaker has to be added to Home Assistant again")
	return nil, nil
}

// ---- Handler für esphomeapi ----

func (s *esphomeSvc) DeviceInfo() esphomeapi.DeviceInfoResponse {
	return esphomeapi.DeviceInfoResponse{Name: s.node(), FriendlyName: s.a.cfg.Get("DEVICE_NAME", hw.DefaultName),
		MACAddress: strings.ToUpper(s.mac), ESPHomeVersion: s.a.version, Model: hw.Model, Manufacturer: hw.Manufacturer,
		SuggestedArea: s.a.st.Voice().Area, VoiceAssistantFeatureFlags: s.voiceFlags()}
}

// voiceFlags: Sprachfunktionen der Firmware, wie bei ESPHome fest: auch ausgeschaltet oder vor dem Hinzufügen. Home
// Assistant legt den Satelliten nach der ersten Auskunft an und öffnet nur dann gleich die Einrichtung der Sprache.
func (s *esphomeSvc) voiceFlags() uint32 {
	if s.a.voice == nil {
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
		if e.state == nil {
			continue
		}
		if m := e.state(); m != nil { // nil: noch nicht bekannt
			out = append(out, m)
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
	case *esphomeapi.SubscribeLogsRequest:
		s.subscribeLogs(c, m.Level)
		return
	}
	if s.voiceMessage(c, m) {
		return
	}
	s.command(m)
	s.kick()
}

func (s *esphomeSvc) Closed(c *esphomeapi.Conn) {
	s.subscribeLogs(c, 0)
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

// renamed: der Name in den Einstellungen ist ein anderer als der gemeldete.
func (s *esphomeSvc) renamed() bool {
	now := s.a.cfg.Get("DEVICE_NAME", hw.DefaultName)
	s.mu.Lock()
	defer s.mu.Unlock()
	was := s.name
	s.name = now
	return was != "" && was != now
}

func (s *esphomeSvc) pushStates() {
	if s.renamed() { // neu ankündigen; Home Assistant liest den Namen beim Verbinden
		s.advertise()
		if s.a.page != nil {
			s.a.page.Reannounce()
		}
		s.mu.Lock()
		srv := s.srv
		s.mu.Unlock()
		if srv != nil {
			logf("ESPHome API: new name, Home Assistant reconnects")
			srv.CloseAll()
		}
		return
	}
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

// esphomeKeyInfo: der Schlüssel, falls Home Assistant neu aufgesetzt wurde und danach fragt (nur für eine angemeldete
// Sitzung, sessionOnlyPaths). Leer, solange der Lautsprecher nicht hinzugefügt ist.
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
