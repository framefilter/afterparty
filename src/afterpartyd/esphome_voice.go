package main

import (
	"slices"
	"strings"
	"sync"
	"time"

	"afterparty/esphomeapi"
)

// Sprachassistent über die ESPHome-API (wie ein ESPHome-Sprachgerät mit Ton über die API):
//   - Das Aktivierungswort erkennt immer der Lautsprecher; erst danach geht eine Anfrage (mit dem Wort) und Ton an
//     Home Assistant, bis zum Ende der Spracherkennung (bzw. der Frist von 20 s).
//   - Die Antwort kommt als Adresse (TTS_END); afterpartyd lädt und spielt sie auf afterparty_announce. Ist sie zu
//     Ende (auch abgebrochen oder gescheitert), meldet das Gerät das wie ESPHome mit VoiceAssistantAnnounceFinished;
//     erst dann verlässt der Satellit in Home Assistant den Zustand "responding".
//   - Antworten und Durchsagen spielen nacheinander, nie gleichzeitig (announcer.Hold): Eine Durchsage während der
//     Antwort wartet, deren Ende meldet dann die Durchsage (Home Assistant wartet auf genau eine Meldung).
//   - Timer, Durchsagen (mit Gong vorweg und auf Wunsch anschließendem Zuhören) und die Wahl der Aktivierungswörter
//     (Konfiguration von Home Assistant, dort zwei Auswahlen "Aktivierungswort", je mit eigenem Assistenten, oder
//     "No wake word").
// Den Kern (Mikrofon, Erkennung, Absenken, Leuchtring) hat voice.go.

type espVoice struct {
	turn   sync.Mutex // taking over and closing, one after the other; before mu
	mu     sync.Mutex
	link   *esphomeLink   // die Verbindung, die den Sprachassistenten abonniert hat
	others []*esphomeLink // subscribed before link and still connected: they get it back
	run    bool           // Anfrage läuft (RUN_END steht aus)
	cont   bool           // Home Assistant erwartet eine Antwort (continue_conversation)
	tts    bool           // diese Anfrage hat eine Antwort (TTS_START)
	spoke  bool           // ihre Antwort spielt oder hat gespielt
	anns   int            // Durchsagen von Home Assistant, deren Ende noch nicht gemeldet ist
	convID string         // Unterhaltung, für Rückfragen 5 Minuten lang dieselbe
	convAt time.Time
	phrase string    // Wortform der laufenden Unterhaltung: wählt in Home Assistant den Assistenten
	runAt  time.Time // Beginn der letzten Anfrage
}

// wakeCooldown: Home Assistant verwirft dieselbe Wortform innerhalb von 2 s als doppeltes Aufwachen
// (assist_pipeline WAKE_WORD_COOLDOWN), auch bei einer Rückfrage; etwas Abstand dazu.
const wakeCooldown = 2200 * time.Millisecond

type esphomeLink struct {
	s *esphomeSvc
	c *esphomeapi.Conn
}

func (l *esphomeLink) sendAudio(data []byte, _ int64) error {
	return l.c.Send(&esphomeapi.VoiceAssistantAudio{Data: data})
}

func (l *esphomeLink) startRun(phrase string) error {
	vs := &l.s.voice
	vs.mu.Lock()
	vs.run = true
	vs.phrase, vs.runAt = phrase, time.Now()
	conv := vs.convID
	if time.Since(vs.convAt) > 5*time.Minute {
		conv = ""
	}
	vs.mu.Unlock()
	return l.c.Send(&esphomeapi.VoiceAssistantRequest{Start: true, ConversationID: conv, Flags: esphomeapi.VoiceRequestUseVAD,
		AudioSettings: &esphomeapi.VoiceAssistantAudioSettings{VolumeMultiplier: 1}, WakeWordPhrase: phrase})
}

func (l *esphomeLink) detected(string) {} // steht in der Anfrage (WakeWordPhrase)

func (l *esphomeLink) endRun() {
	vs := &l.s.voice
	vs.mu.Lock()
	run := vs.run
	vs.run = false
	vs.mu.Unlock()
	if run {
		l.c.Send(&esphomeapi.VoiceAssistantRequest{Start: false})
	}
}

func (l *esphomeLink) close()         { l.c.Close() }
func (l *esphomeLink) String() string { return l.c.Remote.String() }

// current: l ist noch die Verbindung des Sprachassistenten.
func (s *esphomeSvc) current(c *esphomeapi.Conn) *esphomeLink {
	s.voice.mu.Lock()
	defer s.voice.mu.Unlock()
	if s.voice.link != nil && s.voice.link.c == c {
		return s.voice.link
	}
	return nil
}

// voiceMessage behandelt die Nachrichten des Sprachassistenten (false: keine davon).
func (s *esphomeSvc) voiceMessage(c *esphomeapi.Conn, m esphomeapi.Message) bool {
	v := s.a.voice
	switch m := m.(type) {
	case *esphomeapi.SubscribeVoiceAssistantRequest:
		s.subscribeVoice(c, m)
	case *esphomeapi.VoiceAssistantResponse:
		if l := s.current(c); l != nil && m.Error {
			v.endInteraction()
		}
	case *esphomeapi.VoiceAssistantEventResponse:
		if l := s.current(c); l != nil {
			s.voiceEvent(l, m)
		}
	case *esphomeapi.VoiceAssistantAudio: // Antwort als Ton: nicht angefordert (kein SPEAKER), kommt als Adresse
	case *esphomeapi.VoiceAssistantTimerEventResponse:
		s.timer(m)
	case *esphomeapi.VoiceAssistantAnnounceRequest:
		s.voice.mu.Lock()
		s.voice.anns++ // sofort: eine gerade endende Antwort meldet ihr Ende dann nicht selbst
		s.voice.mu.Unlock()
		go s.announce(c, m)
	case *esphomeapi.VoiceAssistantConfigurationRequest:
		if !c.Paired() { // beim Hinzufügen: nur die Liste, ohne die Angebote zu merken
			c.Send(s.voiceConfig())
			return true
		}
		c.Send(s.configHandshake(m))
	case *esphomeapi.VoiceAssistantSetConfiguration:
		s.setWakeWords(m.ActiveWakeWords)
	default:
		return false
	}
	return true
}

func (s *esphomeSvc) subscribeVoice(c *esphomeapi.Conn, m *esphomeapi.SubscribeVoiceAssistantRequest) {
	if !m.Subscribe {
		s.voiceClosed(c)
		return
	}
	if s.voiceFlags() == 0 {
		return
	}
	// Ton geht immer über die API (Merkmal API_AUDIO). Die Bits der Anfrage zählen nicht: aioesphomeapi setzt für
	// API-Ton 4, api.proto nennt 1; Home Assistant wählt den Weg nach den Merkmalen des Geräts.
	s.voice.turn.Lock()
	defer s.voice.turn.Unlock()
	s.voice.mu.Lock()
	s.dropLink(c)
	if old := s.voice.link; old != nil && old.c != c {
		s.voice.others = append(s.voice.others, old)
	}
	s.voice.mu.Unlock()
	s.voiceReady(&esphomeLink{s: s, c: c})
}

// dropLink takes c out of the waiting connections (nil: all); under voice.mu.
func (s *esphomeSvc) dropLink(c *esphomeapi.Conn) {
	s.voice.others = slices.DeleteFunc(s.voice.others, func(l *esphomeLink) bool { return c == nil || l.c == c })
}

// voiceReady: from now on the voice assistant belongs to l; under voice.turn.
func (s *esphomeSvc) voiceReady(l *esphomeLink) {
	s.voice.mu.Lock()
	s.voice.link, s.voice.run, s.voice.cont = l, false, false
	s.voice.mu.Unlock()
	v := s.a.voice
	v.mu.Lock()
	v.active, v.errText, v.errEn = l, "", ""
	v.mu.Unlock()
	logf("ESPHome API: Home Assistant connected, voice assistant ready (%s)", l)
	v.setState("idle")
	v.wake()
}

// voiceClosed: Verbindung c getrennt (nil: alle). The voice assistant goes back to the connection that had it before, if
// that is still there; sonst hat der Satellit keinen Home Assistant mehr.
func (s *esphomeSvc) voiceClosed(c *esphomeapi.Conn) {
	s.voice.turn.Lock()
	defer s.voice.turn.Unlock()
	s.voice.mu.Lock()
	s.dropLink(c)
	l := s.voice.link
	if l == nil || (c != nil && l.c != c) {
		s.voice.mu.Unlock()
		return
	}
	s.voice.link, s.voice.run, s.voice.cont = nil, false, false
	var back *esphomeLink
	if n := len(s.voice.others); n > 0 {
		back, s.voice.others = s.voice.others[n-1], s.voice.others[:n-1]
	}
	s.voice.mu.Unlock()
	v := s.a.voice
	v.mu.Lock()
	was := v.active == voiceLink(l)
	if was {
		v.active = nil
	}
	v.mu.Unlock()
	if was {
		logf("ESPHome API: voice assistant disconnected")
		v.endInteraction()
		v.a.emit("voice", nil)
	}
	if back != nil {
		s.voiceReady(back)
	}
}

func eventData(m *esphomeapi.VoiceAssistantEventResponse) map[string]string {
	d := map[string]string{}
	for _, x := range m.Data {
		d[x.Name] = x.Value
	}
	return d
}

// voiceEvent: Ablauf der Pipeline in Home Assistant.
func (s *esphomeSvc) voiceEvent(l *esphomeLink, m *esphomeapi.VoiceAssistantEventResponse) {
	v, d := s.a.voice, eventData(m)
	switch m.EventType {
	case esphomeapi.VoiceEventRunStart:
		s.voice.mu.Lock()
		s.voice.tts, s.voice.spoke = false, false
		s.voice.mu.Unlock()
		v.beginInteraction()
	case esphomeapi.VoiceEventSTTVADEnd, esphomeapi.VoiceEventSTTEnd:
		v.mu.Lock()
		v.ptt = time.Time{} // Sprache zu Ende: kein Ton mehr an Home Assistant
		if m.EventType == esphomeapi.VoiceEventSTTEnd {
			v.heard = d["text"]
		}
		v.mu.Unlock()
		v.setState("thinking")
		v.wake()
	case esphomeapi.VoiceEventIntentEnd:
		s.voice.mu.Lock()
		s.voice.cont = d["continue_conversation"] == "1"
		if id := d["conversation_id"]; id != "" {
			s.voice.convID, s.voice.convAt = id, time.Now()
		}
		s.voice.mu.Unlock()
	case esphomeapi.VoiceEventTTSStart:
		s.voice.mu.Lock()
		s.voice.tts = true
		s.voice.mu.Unlock()
		v.mu.Lock()
		v.answer = d["text"]
		v.mu.Unlock()
	case esphomeapi.VoiceEventTTSEnd:
		if d["url"] != "" {
			s.voice.mu.Lock()
			s.voice.spoke = true
			s.voice.mu.Unlock()
			v.mu.Lock()
			v.speaking, v.until = true, time.Now().Add(2*time.Minute)
			v.mu.Unlock()
			go s.speak(l, d["url"])
		}
	case esphomeapi.VoiceEventRunEnd:
		s.runEnded(l)
	case esphomeapi.VoiceEventError:
		v.setErr(uiErrorf("Home Assistant: %s", "Home Assistant: %s", d["message"]+" ("+d["code"]+")"))
		s.voice.mu.Lock()
		s.voice.run, s.voice.cont = false, false
		s.voice.mu.Unlock()
		v.endInteraction()
	}
}

// runEnded: RUN_END. Spielt die Antwort noch, geht es nach ihr weiter (speak). Kündigte Home Assistant eine Antwort
// an, ohne Ton zu schicken, ist sie hiermit zu Ende.
func (s *esphomeSvc) runEnded(l *esphomeLink) {
	s.voice.mu.Lock()
	s.voice.run = false
	silent := s.voice.tts && !s.voice.spoke
	s.voice.mu.Unlock()
	if silent {
		s.responseDone(l, false)
	}
	v := s.a.voice
	v.mu.Lock()
	speaking := v.speaking
	v.mu.Unlock()
	if !speaking {
		s.afterAnswer(l)
	}
}

// speak spielt die Antwort (Adresse von Home Assistant) nach einer laufenden Durchsage, wartet ihr Ende ab und meldet es.
func (s *esphomeSvc) speak(l *esphomeLink, url string) {
	v := s.a.voice
	ok := false
	s.a.ann.Hold(func() {
		v.beginInteraction()
		v.mu.Lock()
		v.speaking, v.until = true, time.Now().Add(2*time.Minute)
		v.mu.Unlock()
		v.setState("speaking")
		s.tts.PlayFetched("announce", "Sprachassistent", url)
		waitIdle(s.tts, 2*time.Minute)
		ok = s.tts.LastResult() == "eos"
	})
	s.responseDone(l, ok)
	v.mu.Lock()
	v.speaking = false
	v.mu.Unlock()
	s.voice.mu.Lock()
	run := s.voice.run
	s.voice.mu.Unlock()
	if !run {
		s.afterAnswer(l)
	}
}

// responseDone meldet Home Assistant das Ende der Antwort, außer eine Durchsage wartet: deren Ende zählt dann für beide.
func (s *esphomeSvc) responseDone(l *esphomeLink, ok bool) {
	s.voice.mu.Lock()
	anns := s.voice.anns
	s.voice.mu.Unlock()
	if anns == 0 {
		l.c.Send(&esphomeapi.VoiceAssistantAnnounceFinished{Success: ok})
	}
}

// waitIdle wartet, bis der Player nichts mehr spielt (höchstens d).
func waitIdle(p *player, d time.Duration) {
	deadline := time.Now().Add(d)
	time.Sleep(100 * time.Millisecond)
	for time.Now().Before(deadline) {
		if k, _, _, _ := p.Info(); k == "" {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	p.Stop()
}

// afterAnswer: Rückfrage von Home Assistant: gleich wieder zuhören, mit der Wortform der Unterhaltung (Home Assistant
// wählt danach den Assistenten; leer hieße der erste); sonst ist die Unterhaltung zu Ende.
func (s *esphomeSvc) afterAnswer(l *esphomeLink) {
	s.voice.mu.Lock()
	cont := s.voice.cont && s.voice.link == l && s.voice.anns == 0 // eine Durchsage beendet die Unterhaltung
	s.voice.cont = false
	phrase, wait := s.voice.phrase, wakeCooldown-time.Since(s.voice.runAt)
	s.voice.mu.Unlock()
	if cont && !s.a.st.Voice().Muted {
		if phrase != "" && wait > 0 {
			time.Sleep(wait)
		}
		logErr("ESPHome: follow-up question", s.a.voice.listen(l, phrase))
		return
	}
	s.a.voice.endInteraction()
}

// timer: Timer per Sprache werden eigene Timer, die klingeln (voice_ha.go).
func (s *esphomeSvc) timer(m *esphomeapi.VoiceAssistantTimerEventResponse) {
	typ := map[uint32]string{esphomeapi.TimerStarted: "timer-started", esphomeapi.TimerUpdated: "timer-updated",
		esphomeapi.TimerCancelled: "timer-cancelled", esphomeapi.TimerFinished: "timer-finished"}[m.EventType]
	secs := m.SecondsLeft
	if secs == 0 {
		secs = m.TotalSeconds
	}
	if typ != "" && s.a.voice != nil {
		s.a.voice.timerEvent(typ, haTimer{ID: m.TimerID, Name: m.Name, Secs: int(secs), Active: m.IsActive})
	}
}

// announce: Durchsage über den Sprachassistenten (Gong vorweg) nach einer laufenden Antwort; danach auf Wunsch
// zuhören (start_conversation). Hört der Lautsprecher gerade zu, endet das wie bei ESPHome (Mikrofon aus).
func (s *esphomeSvc) announce(c *esphomeapi.Conn, m *esphomeapi.VoiceAssistantAnnounceRequest) {
	if st := s.a.voice.Status().State; st == "listening" || st == "thinking" {
		s.a.voice.endInteraction()
	}
	var err error
	s.a.ann.Track(func() {
		var rs []announceReq
		if m.PreannounceMediaID != "" {
			rs = append(rs, announceReq{URL: m.PreannounceMediaID, Name: "Gong", fetch: true})
		}
		if m.MediaID != "" {
			name := m.Text
			if name == "" {
				name = "Home Assistant"
			}
			rs = append(rs, announceReq{URL: m.MediaID, Name: name, fetch: true})
		}
		errs := s.a.ann.PlaySeq(rs...)
		for i, e := range errs {
			what := "ESPHome: chime"
			if i == len(rs)-1 && m.MediaID != "" {
				what, err = "ESPHome: announcement", e
			}
			logErr(what, e)
		}
		s.voice.mu.Lock()
		s.voice.anns--
		s.voice.mu.Unlock()
		c.Send(&esphomeapi.VoiceAssistantAnnounceFinished{Success: err == nil})
	})
	if l := s.current(c); l != nil && m.StartConversation && err == nil && !s.a.st.Voice().Muted {
		logErr("ESPHome: conversation", s.a.voice.listen(l, ""))
	}
}

// voiceConfig: angebotene Aktivierungswörter (eindeutige Wortformen, dann Angebote aus Home Assistant zum Laden);
// aktiv sind die eingestellten (bis zu zwei, oder keines).
func (s *esphomeSvc) voiceConfig() *esphomeapi.VoiceAssistantConfigurationResponse {
	set := s.a.st.Voice()
	r := &esphomeapi.VoiceAssistantConfigurationResponse{MaxActiveWakeWords: maxWakeWords}
	taken := map[string]bool{}
	for _, m := range wakeOffered(wakeModels(set.HiddenWakeWords, s.a.version)) {
		langs := m.Languages
		if len(langs) == 0 {
			langs = []string{"en"}
		}
		taken[strings.ToLower(m.Phrase)] = true
		r.AvailableWakeWords = append(r.AvailableWakeWords, esphomeapi.VoiceAssistantWakeWord{ID: m.Name, WakeWord: m.Phrase,
			TrainedLanguages: langs})
	}
	r.AvailableWakeWords = append(r.AvailableWakeWords, s.offeredDownloads(taken)...)
	r.ActiveWakeWords = s.a.activeWakeWords(set)
	return r
}

// setWakeWords: Auswahl aus Home Assistant (die Wörter beider Plätze, ohne Reihenfolge der Plätze); nur angebotene,
// ohne doppelte, höchstens zwei. Eine leere Liste ("No wake word" auf beiden Plätzen) schaltet die Erkennung aus;
// nur unbekannte Wörter ändern nichts. Angebote aus Home Assistant werden erst geladen (esphome_wake.go).
func (s *esphomeSvc) setWakeWords(ids []string) {
	s.newSelection()
	set := s.a.st.Voice()
	offered := wakeOffered(wakeModels(set.HiddenWakeWords, s.a.version))
	var known []string
	for _, id := range ids {
		_, isOffer := s.offer(id)
		if len(known) < maxWakeWords && !slices.Contains(known, id) && (isOffer || slices.ContainsFunc(offered, byName(id))) {
			known = append(known, id)
		}
	}
	if len(ids) > 0 && len(known) == 0 {
		return
	}
	if dl := s.needsDownload(known); len(dl) > 0 {
		logf("ESPHome API: loading %d wake words from Home Assistant, the selection follows", len(dl))
		s.startDownloads(known, dl)
		return
	}
	s.applyWakeWords(known)
}

// applyWakeWords: Plätze setzen (nur, was jetzt verwendbar ist; leer: keines).
func (s *esphomeSvc) applyWakeWords(ids []string) {
	set := s.a.st.Voice()
	models := wakeModels(set.HiddenWakeWords, s.a.version)
	var use []string
	for _, id := range ids {
		if slices.ContainsFunc(models, byName(id)) {
			use = append(use, id)
		}
	}
	if len(ids) > 0 && len(use) == 0 {
		return
	}
	s.a.setWakeSlots(use)
	if len(use) == 0 {
		logf("ESPHome API: no wake word, detection off")
	} else {
		logf("ESPHome API: wake word %s", strings.Join(use, ", "))
	}
}
