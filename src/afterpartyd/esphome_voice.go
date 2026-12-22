//   - Die Antwort kommt als Adresse (TTS_END); afterpartyd lädt und spielt sie auf afterparty_announce. Ist sie zu
//     Ende (auch abgebrochen oder gescheitert), meldet das Gerät das wie ESPHome mit VoiceAssistantAnnounceFinished;
//     erst dann verlässt der Satellit in Home Assistant den Zustand "responding".
//   - Antworten und Durchsagen spielen nacheinander, nie gleichzeitig (announcer.Hold): Eine Durchsage während der
//     Antwort wartet, deren Ende meldet dann die Durchsage (Home Assistant wartet auf genau eine Meldung).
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
