	ext     wakeExt   // Aktivierungswörter aus Home Assistant (esphome_wake.go)
	tsync   timerSync // Abgleich der Timer nach einer Trennung (esphome_timers.go)
	tts     *player   // Antworten des Sprachassistenten (Gerät afterparty_announce)
	logf("ESPHome API: waiting for Home Assistant (port %d, encrypted)", esphomePort)
	logf("ESPHome API: off")
		logf("ESPHome API: %v", err)
		logf("ESPHome API: key file unusable, creating a new key")
	switch m := m.(type) {
	case *esphomeapi.SubscribeHomeAssistantStatesRequest:
		s.subscribeHAStates(c)
		return
	case *esphomeapi.HomeAssistantStateResponse:
		s.haState(c, m)
		return
	}
func (s *esphomeSvc) Closed(c *esphomeapi.Conn) {
	s.timerSyncClosed(c)
	s.voiceClosed(c)
}
		logf("ESPHome API: entities changed, Home Assistant reconnects")
