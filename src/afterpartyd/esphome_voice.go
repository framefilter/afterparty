	logf("ESPHome API: Home Assistant connected, voice assistant ready (%s)", l)
		logf("ESPHome API: voice assistant disconnected")
		logErr("ESPHome: conversation", s.a.voice.listen(l, ""))
