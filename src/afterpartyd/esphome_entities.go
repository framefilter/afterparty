			r := orZero(s.a.wifiFn).RSSI
			t := orZero(s.a.sysFn).TempC
	return &esphomeapi.SwitchStateResponse{Key: esphomeKey("bluetooth_pairing"), State: orZero(s.a.btFn).Open}
	logSave("light ring", s.a.st.Update(func(st *Settings) {
			logErr("ESPHome: station", s.a.RadioPlay(i))
		logSave("microphone", s.a.st.Update(func(st *Settings) { st.Voice.Muted = !m.State }))
		logErr("ESPHome: pairing", s.a.Pair(act))
			logErr("ESPHome: listen", s.a.voice.PushToTalk())
			logf("ESPHome API: restarting afterpartyd at the request of Home Assistant")
				logErr("Restart", restartService("afterpartyd"))
		logf("%s: %v", what, err)
