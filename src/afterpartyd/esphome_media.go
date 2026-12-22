	held   []string // mit Pause angehaltene andere Quellen (sourceHub.Hold)
	m.ha, m.url, m.paused, m.held = ha, url, false, nil
		if src.State == "playing" && !src.Muted { // stumm: angehalten (Hold) oder von einer anderen verdrängt
		logErr("ESPHome: volume", s.a.vol.SetVolume(clamp(int(math.Round(float64(m.Volume)*100)), 0, 100)))
		s.a.src.Hold()
		logErr("ESPHome: mute", s.a.vol.SetMute(m.Command == esphomeapi.MediaCommandMute))
		logErr("ESPHome: volume", s.a.vol.Adjust(5))
		logErr("ESPHome: volume", s.a.vol.Adjust(-5))
		logf("ESPHome API: address refused: %v", err)
			logErr("ESPHome: announcement", s.a.ann.PlayWait(announceReq{URL: url, Name: "Home Assistant", fetch: true}))
	logErr("ESPHome: mute", s.a.vol.SetMute(false))
// pause: hält an, was der Player spielt (Sender oder Adresse von Home Assistant), sonst die anderen Quellen (Hold);
// Play setzt es fort.
		if held := s.a.src.Hold(); len(held) > 0 {
			s.media.mu.Lock()
			s.media.held, s.media.paused = held, true
			s.media.mu.Unlock()
		}
	ha, url, held := s.media.ha && s.media.paused, s.media.url, s.media.held
	s.media.held = nil
	if len(held) > 0 {
		s.media.mu.Lock()
		s.media.paused = false
		s.media.mu.Unlock()
		s.a.src.Release(held)
		return
	}
	logErr("ESPHome: station", s.a.RadioPlay(s.a.RadioIndex()))
