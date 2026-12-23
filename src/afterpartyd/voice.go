package main

import (
	"fmt"
	"io"
	"math"
	"net/netip"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"afterparty/wakeword"
)

// Sprachassistent: Der Lautsprecher ist ein Sprachgerät für Home Assistant (Assist) über die ESPHome-API
// (esphome_voice.go). Das Aktivierungswort erkennt der Lautsprecher selbst (Modus "local", voice_wake.go); erst danach
// geht Ton an Home Assistant, bis zum erkannten Text. Modus "button": zugehört wird nur nach der Aktion "voice" (Taste,
// Oberfläche). Die Antwort spielt über "afterparty_announce"; die Musik wird solange abgesenkt, das Mikrofon schickt
// währenddessen Stille (keine Echounterdrückung: sonst hörte sich der Lautsprecher selbst). Der Leuchtring zeigt
// Zuhören (blau, pulsierend), Nachdenken (kreisend) und Sprechen.
//
// Welches ALSA-Gerät die Mikrofone liefert, ist am Gerät zu prüfen (scripts/smoke.sh listet und misst die
// Aufnahmegeräte); ohne Eintrag (Voice.Mic) bleibt der Satellit aus.
//
// Verbinden darf sich nur Home Assistant von den Adressen in Voice.Allow (voice_allow.go; ohne Eintrag bleibt der Port
// der ESPHome-API zu), und solange das Mikrofon Ton schickt, leuchtet eine LED auf dem Ring (micRing).

type VoiceSettings struct {
	Enabled bool   `json:"enabled"`
	Mic     string `json:"mic"`    // ALSA-Aufnahmegerät, z. B. "afterparty_mic" (Tonkette des Zielgeräts) oder "plughw:2,0"
	Mode    string `json:"mode"`   // local (Aktivierungswort auf dem Gerät, voice_wake.go) | button
	Area    string `json:"area"`   // Bereich in Home Assistant (optional)
	DuckDB  int    `json:"duckDB"` // Musik während Zuhören und Antwort absenken
	Muted   bool   `json:"muted"`  // Mikrofon aus (Privatsphäre)
	Allow   string `json:"allow"`  // Adresse(n) von Home Assistant, die sich verbinden dürfen
	// Aktivierungswörter im Modus local: WakeWords sind die Plätze (höchstens 2, wie wake_word und wake_word_2 in
	// Home Assistant, jeder mit eigenem Assistenten); WakeOff: keines, dann hört der Lautsprecher nur nach einem
	// Tastendruck zu. WakeWord ist das Feld älterer Versionen und nennt immer ein eingebautes Wort (das erste der
	// Plätze, sonst das bisherige): fällt der Lautsprecher auf eine ältere Version zurück, hört er darauf statt auf ein
	// Modell, das sie nicht kennt. HiddenWakeWords: ausgeblendete eingebaute (nirgends angeboten, nie Ersatz).
	WakeWord        string   `json:"wakeWord,omitempty"`
	WakeWords       []string `json:"wakeWords,omitempty"`
	WakeOff         bool     `json:"wakeOff,omitempty"`
	HiddenWakeWords []string `json:"hiddenWakeWords,omitempty"`
}

func defaultVoice() VoiceSettings { return VoiceSettings{Mode: "local", DuckDB: 20} }

// ready: eingeschaltet, mit Mikrofon und erlaubter Adresse von Home Assistant.

const (
	micRate  = 16000
	micChunk = 2048 // Bytes = 1024 Abtastwerte = 64 ms
)

type voiceStatus struct {
	Enabled    bool   `json:"enabled"`
	Connected  bool   `json:"connected"` // Home Assistant verbunden (run-satellite)
	State      string `json:"state"`     // off | idle | listening | thinking | speaking
	Streaming  bool   `json:"streaming"` // Mikrofon schickt Ton an Home Assistant
	Local      bool   `json:"local"`     // Mikrofon hört nur auf dem Gerät auf das Aktivierungswort
	LastHeard  string `json:"lastHeard"`
	LastAnswer string `json:"lastAnswer"`
	Error      string `json:"error"`
	ErrorEn    string `json:"errorEn"`
	Muted      bool   `json:"muted"`

	WakeTest *wakeTestStatus `json:"wakeTest,omitempty"` // Probe eines Aktivierungsworts (wake_live.go)
}

type voiceSat struct {
	a  *app
	mu sync.Mutex

	active   voiceLink
	local    bool // Modus local: Mikrofon läuft, Ton bleibt auf dem Gerät (keine LED)
	dets     []*wakeword.Detector
	test     atomic.Pointer[wakeTest] // Probe eines Aktivierungsworts (eigene Sperre: micWanted hält v.mu)
	ptt      time.Time                // Taste: bis dahin schicken
	pttRun   bool                     // die laufende Pipeline kam von der Taste
	speaking bool
	state    string
	until    time.Time // Ende der Unterhaltung spätestens
	heard    string
	answer   string
	errText  string
	errEn    string
	ducked   bool
	micOn    bool
	lvlRMS   float64 // Pegel des letzten Blocks (dBFS), für die Anzeige in der Oberfläche
	lvlPeak  float64
	lvlAt    time.Time
	kick     chan struct{}
	allowIPs atomic.Pointer[[]netip.Addr] // erlaubte Gegenstellen (voice_allow.go)
	applyMu  sync.Mutex

	pausedTimers map[string]string // Timer per Sprache, gerade angehalten: Kennung -> Name (voice_ha.go)

	// austauschbar für Tests
	arecord func(dev string) *exec.Cmd
	aplay   func(rate, width, ch int) *exec.Cmd // Klang nach dem Aktivierungswort
}

func newVoice(a *app) *voiceSat {
	v := &voiceSat{a: a, state: "off", kick: make(chan struct{}, 1), pausedTimers: map[string]string{}}
	v.arecord = func(dev string) *exec.Cmd {
		return exec.Command("arecord", "-q", "-D", dev, "-f", "S16_LE", "-r", fmt.Sprint(micRate), "-c", "1", "-t", "raw")
	}
	v.aplay = func(rate, width, ch int) *exec.Cmd {
		f := map[int]string{1: "S8", 2: "S16_LE", 4: "S32_LE"}[width]
		if f == "" {
			f = "S16_LE"
		}
		return exec.Command("aplay", "-q", "-D", "afterparty_announce", "-f", f, "-r", fmt.Sprint(rate), "-c", fmt.Sprint(ch), "-t", "raw")
	}
	return v
}

func (v *voiceSat) settings() VoiceSettings { return v.a.st.Voice() }

// Apply wendet die Einstellungen an (beim Start und nach jeder Änderung): erlaubte Adressen, Hinweis bei fehlender
// Adresse, dann die ESPHome-API, über die Home Assistant den Sprachassistenten nutzt.
func (v *voiceSat) Apply() {
	v.applyMu.Lock() // Aufrufe aus Einstellungen (Sprachassistent, Home Assistant) nacheinander
	defer v.applyMu.Unlock()
	v.refreshAllow()
	set := v.settings()
	if set.Enabled && set.Mic != "" && len(v.allowList()) == 0 {
		v.setErr(uiErrorf("voice needs Home Assistant's address: enter it as allowed address, or set the Home Assistant URL",
			"Der Sprachassistent braucht die Adresse von Home Assistant: als erlaubte Adresse eintragen oder die URL von Home Assistant setzen"))
	} else if v.ready(set) {
		v.mu.Lock()
		v.errText, v.errEn = "", ""
		v.mu.Unlock()
	}
	v.wake()
	if v.a.esphome != nil {
		v.a.esphome.Apply() // erlaubte Adressen und Sprachfunktionen gelten dort
	}
	v.a.writePorts()
}

// shutdown trennt Home Assistant vom Satelliten (Tests; die Verbindung selbst gehört der ESPHome-API).
func (v *voiceSat) shutdown() {
	v.mu.Lock()
	act := v.active
	v.active, v.state = nil, "off"
	v.mu.Unlock()
	if act != nil {
		act.close()
	}
	v.endInteraction()
	v.wake()
}

func (v *voiceSat) setErr(err error) {
	v.mu.Lock()
	v.errText, v.errEn = err.Error(), english(err)
	v.mu.Unlock()
	logf("Voice assistant: %v", err)
	v.a.emit("voice", nil)
}

func (v *voiceSat) wake() {
	select {
	case v.kick <- struct{}{}:
	default:
	}
}

func (v *voiceSat) Status() voiceStatus {
	set := v.settings()
	v.mu.Lock()
	defer v.mu.Unlock()
	st := v.state
	if !v.ready(set) {
		st = "off"
	}
	return voiceStatus{Enabled: set.Enabled, Connected: v.active != nil, State: st, Streaming: v.micOn && !v.local, Local: v.local,
		LastHeard: v.heard, LastAnswer: v.answer, Error: v.errText, ErrorEn: v.errEn, Muted: set.Muted, WakeTest: v.wakeTestStatus()}
}

func (v *voiceSat) setState(s string) {
	v.mu.Lock()
	ch := v.state != s
	v.state = s
	v.mu.Unlock()
	if ch {
		v.a.emit("voice", map[string]any{"state": s})
	}
}

// beginInteraction: Musik absenken, Frist setzen (endet spätestens nach 40 s von selbst).
func (v *voiceSat) beginInteraction() {
	set := v.settings()
	v.mu.Lock()
	v.until = time.Now().Add(40 * time.Second)
	duck := !v.ducked && set.DuckDB > 0
	v.ducked = v.ducked || duck
	v.mu.Unlock()
	if duck && v.a.mix != nil {
		v.a.mix.Duck(set.DuckDB)
	}
}

// endInteraction: Musik zurück, Ring aus.
func (v *voiceSat) endInteraction() {
	v.mu.Lock()
	ducked, w := v.ducked, v.active
	v.ducked, v.pttRun, v.ptt, v.until, v.speaking = false, false, time.Time{}, time.Time{}, false
	v.mu.Unlock()
	if ducked && v.a.mix != nil {
		v.a.mix.Duck(0)
	}
	if w != nil {
		w.endRun()
	}
	if v.Status().State != "off" {
		v.setState("idle")
	}
	v.wake()
}

func setPgid(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

// stopRecorder beendet arecord oder aplay samt Prozessgruppe. Erst die Pipe schließen: Ein Recorder, der in die volle
// Pipe schreibt, bekäme sonst nie mit, dass niemand mehr liest (SIGTERM unterbricht das Schreiben nicht, es läuft
// danach weiter), und Wait wartete ewig. Endet er nicht binnen 2 s, SIGKILL.
func stopRecorder(cmd *exec.Cmd, pipe io.Closer) {
	if pipe != nil {
		pipe.Close()
	}
	syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
	done := make(chan struct{})
	go func() {
		cmd.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		<-done
	}
}

// PushToTalk: zuhören ab der Spracherkennung (Taste, Oberfläche).
func (v *voiceSat) PushToTalk() error {
	set := v.settings()
	if !v.ready(set) {
		return uiErrorf("voice assistant is off", "Sprachassistent ist aus")
	}
	if set.Muted {
		return uiErrorf("microphone is off", "Mikrofon ist aus")
	}
	v.mu.Lock()
	w := v.active
	v.mu.Unlock()
	if w == nil {
		return uiErrorf("Home Assistant is not connected", "Home Assistant ist nicht verbunden")
	}
	return v.listen(w, "")
}

// listen: Pipeline ab der Spracherkennung, Ton bis zum erkannten Text (höchstens 20 s); Taste oder Aktivierungswort.
func (v *voiceSat) listen(w voiceLink, phrase string) error {
	v.mu.Lock()
	v.ptt, v.pttRun = time.Now().Add(20*time.Second), true
	prev := v.state
	v.mu.Unlock()
	// Zustand vor der Anfrage: Home Assistant kann antworten (erkannter Text -> "thinking"), bevor startRun zurückkommt
	v.setState("listening")
	if err := w.startRun(phrase); err != nil {
		v.setState(prev)
		return err
	}
	v.beginInteraction()
	v.wake()
	return nil
}

// ToggleMute schaltet das Mikrofon aus/an (Aktion voice_mute).
func (v *voiceSat) ToggleMute() error {
	err := v.a.st.Update(func(s *Settings) { s.Voice.Muted = !s.Voice.Muted })
	v.a.emit("settings", nil)
	v.wake()
	return err
}

// micWanted: soll das Mikrofon gerade laufen?
func (v *voiceSat) micWanted() (voiceLink, bool) {
	set := v.settings()
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.active == nil || !v.ready(set) || set.Muted {
		return v.active, false
	}
	return v.active, time.Now().Before(v.ptt) || len(v.listenWords(set)) > 0
}

// sendNow: Ton geht gerade an Home Assistant (nach Taste oder Aktivierungswort).
func (v *voiceSat) sendNow() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return time.Now().Before(v.ptt)
}

// Run: Mikrofon nach Bedarf starten/stoppen, Ton an Home Assistant; Unterhaltungen mit Frist beenden.
func (v *voiceSat) Run() {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		if w, want := v.micWanted(); want {
			v.capture(w)
			continue
		}
		v.mu.Lock()
		over := !v.until.IsZero() && time.Now().After(v.until)
		v.mu.Unlock()
		if over {
			v.endInteraction()
		}
		select {
		case <-v.kick:
		case <-t.C:
		}
	}
}

// capture läuft, solange das Mikrofon gebraucht wird.
func (v *voiceSat) capture(w voiceLink) {
	set := v.settings()
	cmd := v.arecord(set.Mic)
	setPgid(cmd)
	out, err := cmd.StdoutPipe()
	cmd.Stderr = &alsaTraceFilter{w: os.Stderr}
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		v.setErr(uiErrorf("microphone %s: %v", "Mikrofon %s: %v", set.Mic, err))
		time.Sleep(5 * time.Second)
		return
	}
	v.mu.Lock()
	v.micOn = true
	v.mu.Unlock()
	v.a.emit("voice", nil)
	defer func() {
		stopRecorder(cmd, out)
		v.mu.Lock()
		v.micOn, v.local = false, false
		v.mu.Unlock()
		v.a.emit("voice", nil)
	}()
	// Inzwischen abgeschaltet (zwischen micWanted und micOn): nichts mehr laden. Wer micOn aus gesehen hat, darf
	// sich darauf verlassen, dass hier nichts mehr geschieht (stopVoice in den Tests).
	if _, want := v.micWanted(); !want {
		return
	}
	words := v.listenWords(set)
	var grp *wakeword.Group
	if len(words) > 0 {
		dets := v.detectors(words)
		if len(dets) == 0 {
			time.Sleep(5 * time.Second)
			return
		}
		grp = wakeword.NewGroup(dets...)
	}
	buf := make([]byte, micChunk)
	zero := make([]byte, micChunk)
	samples := make([]int16, micChunk/2)
	start := time.Now()
	for {
		if _, err := io.ReadFull(out, buf); err != nil {
			v.setErr(uiErrorf("microphone %s stopped delivering audio", "Mikrofon %s liefert nichts mehr", set.Mic))
			time.Sleep(3 * time.Second)
			return
		}
		rms, peak := levelS16(buf)
		v.mu.Lock()
		v.lvlRMS, v.lvlPeak, v.lvlAt = rms, peak, time.Now()
		v.mu.Unlock()
		if !v.stillWanted(w, words) {
			return
		}
		v.mu.Lock()
		speaking, over := v.speaking, !v.until.IsZero() && time.Now().After(v.until)
		v.mu.Unlock()
		if over {
			v.endInteraction()
		}
		if v.keepLocal(grp) {
			if !speaking { // die eigene Antwort könnte das Wort enthalten
				v.hearWake(w, grp, buf, samples)
			}
			continue
		}
		data := buf
		if speaking {
			data = zero // eigene Antwort nicht aufnehmen
		}
		ts := time.Since(start).Milliseconds()
		if err := w.sendAudio(data, ts); err != nil {
			w.close()
			return
		}
	}
}

// stillWanted: die Aufnahme für w, die auf words hört, soll weiterlaufen.
func (v *voiceSat) stillWanted(w voiceLink, words []string) bool {
	cur, want := v.micWanted()
	return want && cur == w && !v.stale(words)
}

// level: Pegel der laufenden Aufnahme (ok = frisch, höchstens 1 s alt).
func (v *voiceSat) level() (rms, peak float64, ok bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if !v.micOn || time.Since(v.lvlAt) > time.Second {
		return 0, 0, false
	}
	return v.lvlRMS, v.lvlPeak, true
}

// voiceScene: Leuchtring während einer Unterhaltung (Cortana-Blau 27,80,180).
func (a *app) voiceScene(now time.Time, fr *ringFrame) bool {
	if a.voice == nil {
		return false
	}
	st := a.voice.Status().State
	base := [3]float64{27, 80, 180}
	t := float64(now.UnixNano()%int64(4*time.Second)) / float64(4*time.Second)
	switch st {
	case "listening":
		k := 0.55 + 0.45*math.Sin(2*math.Pi*t*2)
		for i := range fr {
			fr[i] = [3]byte{byte(base[0] * k), byte(base[1] * k), byte(base[2] * k)}
		}
	case "thinking":
		head := int(t*float64(vizLEDs)*2) % vizLEDs
		for i := range fr {
			d := (i - head + vizLEDs) % vizLEDs
			k := math.Max(0.08, 1-float64(d)*0.3)
			fr[i] = [3]byte{byte(base[0] * k), byte(base[1] * k), byte(base[2] * k)}
		}
	case "speaking":
		for i := range fr {
			fr[i] = [3]byte{byte(base[0] * 0.8), byte(base[1] * 0.8), byte(base[2] * 0.8)}
		}
	default:
		return false
	}
	return true
}

// streaming: das Mikrofon schickt gerade Ton an Home Assistant (nicht: hört nur auf dem Gerät auf das Wort).
func (v *voiceSat) streaming() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.micOn && !v.local
}

// micColor: Mikrofon-LED, gedämpftes Cortana-Blau.
var micColor = [3]byte{11, 32, 72}

// micRing setzt über jedes Bild des Rings die Mikrofon-LED (Start-LED, Viz.Rotate), solange das Mikrofon streamt:
// im Modus wake also dauernd, solange Home Assistant verbunden und das Mikrofon an ist.
type micRing struct {
	w ringWriter
	a *app
}

func (m micRing) Write(f *ringFrame) error {
	if m.a.voice == nil || !m.a.voice.streaming() {
		return m.w.Write(f)
	}
	out := *f
	i := (m.a.st.Viz().Rotate%vizLEDs + vizLEDs) % vizLEDs
	out[i] = micColor
	return m.w.Write(&out)
}

// micScene: Mikrofon streamt, aber Visualizer oder statischer Ring zeigen nichts: dunkler Ring, micRing setzt die LED.
func (a *app) micScene(now time.Time, fr *ringFrame) bool {
	if a.voice == nil || !a.voice.streaming() {
		return false
	}
	set := a.st.Viz()
	_, muted, _ := a.vol.Get()
	if set.Mode == "static" || (set.Mode != "off" && !muted && a.viz.playing.Load()) {
		return false
	}
	*fr = ringFrame{}
	return true
}

// check setzt Standardwerte, hält Zahlen in Grenzen und verlangt einen schlichten ALSA-Namen.
func (v *VoiceSettings) check() error {
	v.DuckDB = clamp(v.DuckDB, 0, 40)
	if v.Mode != "button" {
		v.Mode = "local" // auch "wake" älterer Versionen (Aktivierungswort in Home Assistant, nur über Wyoming)
	}
	if err := v.checkWake(); err != nil {
		return err
	}
	v.Mic = strings.TrimSpace(v.Mic)
	if v.Mic != "" && !micAllowed(v.Mic) {
		return uiErrorf("microphone: ALSA device name like afterparty_mic or plughw:2,0", "Mikrofon: ALSA-Gerätename wie afterparty_mic oder plughw:2,0")
	}
	allow := splitAllow(v.Allow)
	for _, a := range allow {
		if _, err := netip.ParseAddr(a); err != nil {
			return uiErrorf("allowed address: IP address of Home Assistant like 192.168.1.10", "Erlaubte Adresse: IP-Adresse von Home Assistant wie 192.168.1.10")
		}
	}
	v.Allow = strings.Join(allow, ", ")
	return nil
}
