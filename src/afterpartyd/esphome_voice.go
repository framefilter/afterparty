	"slices"
	"strings"
//   - Die Antwort kommt als Adresse (TTS_END); afterpartyd lädt und spielt sie auf afterparty_announce. Ist sie zu
//     Ende (auch abgebrochen oder gescheitert), meldet das Gerät das wie ESPHome mit VoiceAssistantAnnounceFinished;
//     erst dann verlässt der Satellit in Home Assistant den Zustand "responding".
//   - Antworten und Durchsagen spielen nacheinander, nie gleichzeitig (announcer.Hold): Eine Durchsage während der
//     Antwort wartet, deren Ende meldet dann die Durchsage (Home Assistant wartet auf genau eine Meldung).
//   - Timer, Durchsagen (mit Gong vorweg und auf Wunsch anschließendem Zuhören) und die Wahl der Aktivierungswörter
//     (Konfiguration von Home Assistant, dort zwei Auswahlen "Aktivierungswort", je mit eigenem Assistenten, oder
//     "No wake word").
	tts    bool         // diese Anfrage hat eine Antwort (TTS_START)
	spoke  bool         // ihre Antwort spielt oder hat gespielt
	anns   int          // Durchsagen von Home Assistant, deren Ende noch nicht gemeldet ist
	phrase string    // Wortform der laufenden Unterhaltung: wählt in Home Assistant den Assistenten
	runAt  time.Time // Beginn der letzten Anfrage
// wakeCooldown: Home Assistant verwirft dieselbe Wortform innerhalb von 2 s als doppeltes Aufwachen
// (assist_pipeline WAKE_WORD_COOLDOWN), auch bei einer Rückfrage; etwas Abstand dazu.
const wakeCooldown = 2200 * time.Millisecond

	vs.phrase, vs.runAt = phrase, time.Now()
		s.voice.mu.Lock()
		s.voice.anns++ // sofort: eine gerade endende Antwort meldet ihr Ende dann nicht selbst
		s.voice.mu.Unlock()
		c.Send(s.configHandshake(m))
		s.setWakeWords(m.ActiveWakeWords)
	logf("ESPHome API: Home Assistant connected, voice assistant ready (%s)", l)
		logf("ESPHome API: voice assistant disconnected")
		s.voice.mu.Lock()
		s.voice.tts, s.voice.spoke = false, false
		s.voice.mu.Unlock()
		s.voice.mu.Lock()
		s.voice.tts = true
		s.voice.mu.Unlock()
			s.voice.mu.Lock()
			s.voice.spoke = true
			s.voice.mu.Unlock()
// runEnded: RUN_END. Spielt die Antwort noch, geht es nach ihr weiter (speak). Kündigte Home Assistant eine Antwort
// an, ohne Ton zu schicken, ist sie hiermit zu Ende.
	silent := s.voice.tts && !s.voice.spoke
	if silent {
		s.responseDone(l, false)
	}
// speak spielt die Antwort (Adresse von Home Assistant) nach einer laufenden Durchsage, wartet ihr Ende ab und meldet es.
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
// responseDone meldet Home Assistant das Ende der Antwort, außer eine Durchsage wartet: deren Ende zählt dann für beide.
func (s *esphomeSvc) responseDone(l *esphomeLink, ok bool) {
	s.voice.mu.Lock()
	anns := s.voice.anns
	s.voice.mu.Unlock()
	if anns == 0 {
		l.c.Send(&esphomeapi.VoiceAssistantAnnounceFinished{Success: ok})
	}
}

// afterAnswer: Rückfrage von Home Assistant: gleich wieder zuhören, mit der Wortform der Unterhaltung (Home Assistant
// wählt danach den Assistenten; leer hieße der erste); sonst ist die Unterhaltung zu Ende.
	cont := s.voice.cont && s.voice.link == l && s.voice.anns == 0 // eine Durchsage beendet die Unterhaltung
	phrase, wait := s.voice.phrase, wakeCooldown-time.Since(s.voice.runAt)
		if phrase != "" && wait > 0 {
			time.Sleep(wait)
		}
		logErr("ESPHome: follow-up question", s.a.voice.listen(l, phrase))
// announce: Durchsage über den Sprachassistenten (Gong vorweg) nach einer laufenden Antwort; danach auf Wunsch
// zuhören (start_conversation). Hört der Lautsprecher gerade zu, endet das wie bei ESPHome (Mikrofon aus).
	if st := s.a.voice.Status().State; st == "listening" || st == "thinking" {
		s.a.voice.endInteraction(false)
	}
	s.a.ann.Track(func() {
		var rs []announceReq
		if m.PreannounceMediaID != "" {
			rs = append(rs, announceReq{URL: m.PreannounceMediaID, Name: "Gong", fetch: true})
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
		logErr("ESPHome: conversation", s.a.voice.listen(l, ""))
// voiceConfig: angebotene Aktivierungswörter (eindeutige Wortformen, dann Angebote aus Home Assistant zum Laden);
// aktiv sind die eingestellten (bis zu zwei, oder keines).
	set := s.a.st.Voice()
	r := &esphomeapi.VoiceAssistantConfigurationResponse{MaxActiveWakeWords: maxWakeWords}
	taken := map[string]bool{}
	for _, m := range wakeOffered(wakeModels(set.HiddenWakeWords, s.a.version)) {
		taken[strings.ToLower(m.Phrase)] = true
	r.AvailableWakeWords = append(r.AvailableWakeWords, s.offeredDownloads(taken)...)
	r.ActiveWakeWords = s.a.activeWakeWords(set)
// setWakeWords: Auswahl aus Home Assistant (die Wörter beider Plätze, ohne Reihenfolge der Plätze); nur angebotene,
// ohne doppelte, höchstens zwei. Eine leere Liste ("No wake word" auf beiden Plätzen) schaltet die Erkennung aus;
// nur unbekannte Wörter ändern nichts. Angebote aus Home Assistant werden erst geladen (esphome_wake.go).
func (s *esphomeSvc) setWakeWords(ids []string) {
	s.newSelection()
	set := s.a.st.Voice()
	offered := wakeOffered(wakeModels(set.HiddenWakeWords, s.a.version))
	var known []string
		_, isOffer := s.offer(id)
		if len(known) < maxWakeWords && !slices.Contains(known, id) && (isOffer || slices.ContainsFunc(offered, byName(id))) {
			known = append(known, id)
	if len(ids) > 0 && len(known) == 0 {
		return
	}
	if dl := s.needsDownload(known); len(dl) > 0 {
		logf("ESPHome API: loading %d wake words from Home Assistant, the selection follows", len(dl))
		s.startDownloads(known, dl)
		return
	}
	s.applyWakeWords(known)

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
