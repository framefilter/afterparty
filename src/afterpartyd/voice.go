package main

import (
	"bufio"
	"fmt"
	"io"
	"math"
	"net"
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

// Sprachassistent: Der Lautsprecher wird ein Wyoming-Satellit für Home Assistant (Assist). Home Assistant verbindet
// sich zum Lautsprecher (TCP, Standard 10700; per mDNS als _wyoming._tcp gefunden oder von Hand eingetragen).
//
// Modus "wake": Nach run-satellite schickt der Lautsprecher dauernd Mikrofon-Ton (16 kHz, 16 bit, mono); das
// Aktivierungswort erkennt Home Assistant (openWakeWord), danach Spracherkennung, Antwort, Sprachausgabe.
// Modus "button": Zugehört wird nur nach der Aktion "voice" (Taste, Oberfläche): Pipeline ab der Spracherkennung.
// Die Antwort spielt über "afterparty_announce"; die Musik wird solange abgesenkt, das Mikrofon schickt währenddessen
// Stille (keine Echounterdrückung: sonst hörte sich der Lautsprecher selbst). Der Leuchtring zeigt Zuhören (blau,
// pulsierend), Nachdenken (kreisend) und Sprechen.
// Mit der ESPHome-API (HA.Link "esphome") spricht derselbe Satellit über esphome_voice.go statt Wyoming (voiceLink).
//
// Welches ALSA-Gerät die Mikrofone liefert, ist am Gerät zu prüfen (scripts/smoke.sh listet und misst die
// Aufnahmegeräte); ohne Eintrag (Voice.Mic) bleibt der Satellit aus.
//
// Wyoming kennt keine Anmeldung. Deshalb: Verbindungen nur von den Adressen in Voice.Allow (ohne Eintrag bleibt der
// Satellit aus), kein Wechsel zu einem zweiten Client, solange Home Assistant verbunden ist, und eine LED auf dem
// Ring, solange das Mikrofon Ton schickt (micRing).

type VoiceSettings struct {
	Enabled bool   `json:"enabled"`
	Port    int    `json:"port"`   // Standard 10700
	Mic     string `json:"mic"`    // ALSA-Aufnahmegerät, z. B. "afterparty_mic" (Tonkette des Zielgeräts) oder "plughw:2,0"
	Mode    string `json:"mode"`   // wake | button | local (Aktivierungswort auf dem Gerät, voice_wake.go)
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

func defaultVoice() VoiceSettings { return VoiceSettings{Port: 10700, Mode: "wake", DuckDB: 20} }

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

	ln       net.Listener
	port     int
	active   voiceLink
	stream   bool // Modus wake: dauernd schicken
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
	out      *exec.Cmd
	outIn    io.WriteCloser

	pausedTimers map[string]string // Timer per Sprache, gerade angehalten: Kennung -> Name (voice_ha.go)

	// austauschbar für Tests
	arecord func(dev string) *exec.Cmd
	aplay   func(rate, width, ch int) *exec.Cmd
	zc      func(port int) func() // mDNS-Anmeldung, liefert die Abmeldung
	unzc    func()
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

// settings: Mit der ESPHome-API erkennt immer der Lautsprecher das Aktivierungswort (Modus wake wird local): Ton geht
// erst nach dem Wort an Home Assistant.
func (v *voiceSat) settings() VoiceSettings {
	set, link := v.a.st.VoiceLink()
	if link == "esphome" && set.Mode == "wake" {
		set.Mode = "local"
	}
	return set
}

// Apply startet oder stoppt den Satelliten nach den Einstellungen (beim Start und nach jeder Änderung).
func (v *voiceSat) Apply() {
	v.applyMu.Lock() // Aufrufe aus Einstellungen (Sprachassistent, Home Assistant) nacheinander
	defer v.applyMu.Unlock()
	v.refreshAllow()
	set := v.settings()
	_, link := v.a.st.VoiceLink()
	on := v.ready(set) && link != "esphome" // Wyoming nur in der alten Anbindung
	v.mu.Lock()
	running, port := v.ln != nil, v.port
	v.mu.Unlock()
	if running && (!on || port != set.Port) {
		v.shutdown()
		running = false
	}
	if on && !running {
		ln, err := net.Listen("tcp", fmt.Sprintf(":%d", set.Port))
		if err != nil {
			v.setErr(uiErrorf("port %d: %v", "Port %d: %v", set.Port, err))
			return
		}
		v.mu.Lock()
		v.ln, v.port, v.state, v.errText, v.errEn = ln, set.Port, "idle", "", ""
		if v.zc != nil {
			v.unzc = v.zc(set.Port)
		}
		v.mu.Unlock()
		logf("Voice assistant: waiting for Home Assistant (port %d, microphone %s, mode %s)", set.Port, set.Mic, set.Mode)
		go v.accept(ln)
	}
	if set.Enabled && set.Mic != "" && len(v.allowList()) == 0 {
		v.setErr(uiErrorf("voice needs Home Assistant's address: enter it as allowed address, or set the Home Assistant URL",
			"Der Sprachassistent braucht die Adresse von Home Assistant: als erlaubte Adresse eintragen oder die URL von Home Assistant setzen"))
	}
	v.a.writePorts()
	v.wake()
	if v.a.esphome != nil {
		v.a.esphome.Apply() // erlaubte Adressen und Sprachfunktionen gelten auch dort
	}
}

func (v *voiceSat) shutdown() {
	v.mu.Lock()
	ln, act, unzc := v.ln, v.active, v.unzc
	v.ln, v.active, v.unzc, v.state, v.stream = nil, nil, nil, "off", false
	v.mu.Unlock()
	if ln != nil {
		ln.Close()
	}
	if act != nil {
		act.close()
	}
	if unzc != nil {
		unzc()
	}
	v.endInteraction(false)
	v.wake()
}

// listenPort: Port des Wyoming-Satelliten, solange er lauscht (sonst 0).
func (v *voiceSat) listenPort() int {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.ln == nil {
		return 0
	}
	return v.port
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

func (v *voiceSat) accept(ln net.Listener) {
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		if !v.allowed(c.RemoteAddr()) {
			logf("Voice assistant: connection from %s refused (not Home Assistant)", c.RemoteAddr())
			c.Close()
			continue
		}
		go v.serve(&wyConn{c: c})
	}
}

// claim: w wird der verbundene Home Assistant, wenn kein anderer verbunden ist.
func (v *voiceSat) claim(w *wyConn) bool {
	set := v.settings()
	v.mu.Lock()
	var old voiceLink
	if v.active != nil && v.active != w {
		if cur, ok := v.active.(*wyConn); !ok || !sameHost(cur.c.RemoteAddr(), w.c.RemoteAddr()) {
			v.mu.Unlock()
			logf("Voice assistant: second client %s refused, Home Assistant is connected", w.c.RemoteAddr())
			return false
		}
		old = v.active // Home Assistant verbindet sich neu, die alte Verbindung ist tot
	}
	v.active, v.stream, v.errText, v.errEn = w, set.Mode == "wake", "", ""
	v.mu.Unlock()
	if old != nil {
		old.close()
	}
	logf("Voice assistant: Home Assistant connected (%s)", w.c.RemoteAddr())
	if set.Mode == "wake" {
		runPipeline(w, "wake")
	}
	v.setState("idle")
	v.wake()
	return true
}

// owns: w ist der verbundene Home Assistant. Andere Verbindungen dürfen nur describe, ping und run-satellite.
func (v *voiceSat) owns(w *wyConn, typ string) bool {
	if typ == "describe" || typ == "ping" || typ == "run-satellite" {
		return true
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.active == w
}

func (v *voiceSat) info() map[string]any {
	set := v.settings()
	var area any
	if set.Area != "" {
		area = set.Area
	}
	name := v.a.cfg.Get("DEVICE_NAME", hw.DefaultName)
	return map[string]any{
		"asr": []any{}, "tts": []any{}, "handle": []any{}, "intent": []any{}, "wake": v.wakeInfo(set), "mic": []any{}, "snd": []any{},
		"satellite": map[string]any{"name": name, "description": "Afterparty " + name, "attribution": map[string]any{"name": "Afterparty", "url": ""},
			"installed": true, "version": v.a.version, "area": area},
	}
}

func runPipeline(w *wyConn, start string) error {
	restart := start == "wake"
	return w.send("run-pipeline", map[string]any{"start_stage": start, "end_stage": "tts", "restart_on_end": restart}, nil)
}

func (v *voiceSat) serve(w *wyConn) {
	defer func() {
		w.c.Close()
		v.mu.Lock()
		was := v.active == w
		if was {
			v.active, v.stream = nil, false
		}
		v.mu.Unlock()
		if was {
			logf("Voice assistant: Home Assistant disconnected")
			v.endInteraction(false)
			v.wake()
			v.a.emit("voice", nil)
		}
	}()
	r := bufio.NewReaderSize(w.c, 64<<10)
	for {
		w.c.SetReadDeadline(time.Now().Add(2 * time.Minute))
		ev, err := readWyoming(r)
		if err != nil {
			return
		}
		if !v.owns(w, ev.Type) {
			continue
		}
		switch ev.Type {
		case "describe":
			w.send("info", v.info(), nil)
		case "ping":
			w.send("pong", map[string]any{"text": wyStr(ev.Data, "text")}, nil)
		case "run-satellite":
			if !v.claim(w) {
				return
			}
		case "pause-satellite":
			v.mu.Lock()
			if v.active == w {
				v.stream = false
			}
			v.mu.Unlock()
			v.wake()
		case "detection", "transcribe", "voice-started":
			v.beginInteraction()
			v.setState("listening")
		case "voice-stopped":
			v.setState("thinking")
		case "transcript":
			v.mu.Lock()
			v.heard = wyStr(ev.Data, "text")
			v.ptt = time.Time{} // Text erkannt: kein Ton mehr an Home Assistant
			v.mu.Unlock()
			v.setState("thinking")
		case "synthesize":
			v.mu.Lock()
			v.answer = wyStr(ev.Data, "text")
			v.mu.Unlock()
		case "audio-start":
			v.startOutput(wyInt(ev.Data, "rate", 22050), wyInt(ev.Data, "width", 2), wyInt(ev.Data, "channels", 1))
		case "audio-chunk":
			v.mu.Lock()
			in := v.outIn
			v.mu.Unlock()
			if in != nil && len(ev.Payload) > 0 {
				in.Write(ev.Payload)
			}
		case "audio-stop":
			go v.finishOutput(w)
		case "error":
			v.setErr(uiErrorf("Home Assistant: %s", "Home Assistant: %s", wyStr(ev.Data, "text")))
			v.endInteraction(true)
		case "timer-started", "timer-updated", "timer-cancelled", "timer-finished":
			logf("Voice assistant: %s %v", ev.Type, ev.Data)
			v.timerEvent(ev.Type, ev.Data)
		}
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

// endInteraction: Musik zurück, Ring aus; nach einer Taste im Modus wake wieder auf das Aktivierungswort hören.
func (v *voiceSat) endInteraction(restartWake bool) {
	v.mu.Lock()
	ducked, w, ptt := v.ducked, v.active, v.pttRun
	v.ducked, v.pttRun, v.ptt, v.until, v.speaking = false, false, time.Time{}, time.Time{}, false
	stream := v.stream
	v.mu.Unlock()
	if ducked && v.a.mix != nil {
		v.a.mix.Duck(0)
	}
	if w != nil {
		w.endRun()
	}
	if wy, ok := w.(*wyConn); ok && restartWake && ptt && stream {
		runPipeline(wy, "wake")
	}
	if v.Status().State != "off" {
		v.setState("idle")
	}
	v.wake()
}

func (v *voiceSat) startOutput(rate, width, ch int) {
	v.stopOutput()
	cmd := v.aplay(rate, width, ch)
	setPgid(cmd)
	in, err := cmd.StdinPipe()
	if err != nil || cmd.Start() != nil {
		v.setErr(uiErrorf("aplay for the answer does not start", "aplay für die Antwort startet nicht"))
		return
	}
	v.mu.Lock()
	v.out, v.outIn, v.speaking = cmd, in, true
	v.until = time.Now().Add(2 * time.Minute)
	v.mu.Unlock()
	v.beginInteraction()
	v.setState("speaking")
}

func (v *voiceSat) stopOutput() {
	v.mu.Lock()
	cmd, in := v.out, v.outIn
	v.out, v.outIn = nil, nil
	v.mu.Unlock()
	if cmd != nil {
		stopRecorder(cmd, in)
	} else if in != nil {
		in.Close()
	}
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

// finishOutput: Antwort zu Ende spielen lassen, dann "played" melden.
func (v *voiceSat) finishOutput(w *wyConn) {
	v.mu.Lock()
	cmd, in := v.out, v.outIn
	v.out, v.outIn = nil, nil
	v.mu.Unlock()
	if in != nil {
		in.Close()
	}
	if cmd != nil {
		cmd.Wait()
	}
	w.send("played", nil, nil)
	v.endInteraction(true)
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
	return v.active, v.stream || time.Now().Before(v.ptt) || len(v.listenWords(set)) > 0
}

// sendNow: Ton geht gerade an Home Assistant (wake: immer, sonst nach Taste oder Aktivierungswort).
func (v *voiceSat) sendNow() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.stream || time.Now().Before(v.ptt)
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
			v.endInteraction(true)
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
			v.endInteraction(true)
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
	if v.Port == 0 {
		v.Port = 10700
	}
	v.Port = clamp(v.Port, 1024, 65535)
	v.DuckDB = clamp(v.DuckDB, 0, 40)
	if v.Mode != "button" && v.Mode != "local" {
		v.Mode = "wake"
	}
	if err := v.checkWake(); err != nil {
		return err
	}
	v.Mic = strings.TrimSpace(v.Mic)
	if strings.ContainsAny(v.Mic, " \t'\"$`;|&") {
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
