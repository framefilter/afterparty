package main

import (
	"net"
	"time"
)

// Sprachassistent und Home Assistant: Timer per Sprache und das gezielte Stummschalten des Mikrofons.
//
// Timer: Home Assistant meldet einem Wyoming-Satelliten die Timer, die per Sprache gestellt wurden; klingeln muss der
// Satellit selbst. Jeder wird ein eigener Timer (Timer.Voice = Kennung von Home Assistant): sichtbar in der Oberfläche
// und in Home Assistant, klingelt wie jeder Timer und übersteht einen Neustart. Timer mit einem Befehl ("in 5 Minuten
// Licht aus") führt Home Assistant selbst aus, sie klingeln nicht. Angehaltene Timer verschwinden, bis sie weiterlaufen.

// timerEvent verarbeitet timer-started, timer-updated, timer-cancelled und timer-finished.
func (v *voiceSat) timerEvent(typ string, d map[string]any) {
	id := wyStr(d, "id")
	if id == "" || v.a.sch == nil {
		return
	}
	secs := wyInt(d, "total_seconds", 0)
	switch typ {
	case "timer-started":
		if d["command"] != nil {
			logf("Voice assistant: timer %s has a command, Home Assistant runs it", id)
			return
		}
		v.startVoiceTimer(id, wyStr(d, "name"), secs)
	case "timer-updated":
		name := v.dropVoiceTimer(id)
		if active, _ := d["is_active"].(bool); active {
			v.startVoiceTimer(id, name, secs)
		} else {
			v.mu.Lock()
			v.pausedTimers[id] = name
			v.mu.Unlock()
		}
	case "timer-cancelled":
		v.dropVoiceTimer(id)
	case "timer-finished":
		v.finishVoiceTimer(id)
	}
}

// finishVoiceTimer: Home Assistant meldet den Timer fertig: er klingelt jetzt. Zu seiner Zeit kommt die Meldung oft
// einen Augenblick vor dem eigenen Ende; vorzeitig beendet heißt erst mehr als earlyFinish davor.
func (v *voiceSat) finishVoiceTimer(id string) {
	const earlyFinish = 2 * time.Second
	now := v.a.clock()
	logSave("timer", v.a.st.Update(func(s *Settings) {
		for i := range s.Timers {
			if t := &s.Timers[i]; t.Voice == id && t.End.After(now) {
				if t.End.Sub(now) > earlyFinish {
					logf("Timer %q finished early in Home Assistant (%s left): ringing now", t.Name, t.End.Sub(now).Round(time.Second))
				}
				t.End = now
			}
		}
	}))
}

// reconcileTimers: erster Zustand der Timer-Liste von Home Assistant nach dem Verbinden (active = dort laufende).
// Betrachtet werden die eigenen Timer von Home Assistant, die vor dieser Verbindung begannen und noch nicht klingeln.
// Die Liste verrät nur die Anzahl: leer kann abgebrochen heißen, aber auch einen Neustart oder Absturz von Home
// Assistant (die Liste liegt dort nur im Speicher); kürzer sagt nicht, welcher fehlt. Ein verpasster Timer wiegt
// schwerer als einer, der trotz Abbruch klingelt: es bleiben alle, die Entscheidung steht im Protokoll. Heraus nimmt
// einen Timer nur ein Abbruch oder Ende von Home Assistant (timer-cancelled, timer-finished).
func (v *voiceSat) reconcileTimers(active int, since time.Time) {
	now := v.a.clock()
	k := 0
	for _, t := range v.a.st.Snapshot().Timers {
		if t.Voice != "" && t.End.After(now) && t.End.Add(-time.Duration(t.Total)*time.Second).Before(since) {
			k++
		}
	}
	switch {
	case k > 0 && active == 0:
		logf("Voice timers after reconnect: Home Assistant reports no running timers (restarted, crashed or cancelled them while the speaker was offline; it does not say which): the speaker's %d keep running", k)
	case k > 0 && active < k:
		logf("Voice timers after reconnect: Home Assistant runs %d of the speaker's %d; it does not say which ended: all keep running", active, k)
	case k > 0:
		logf("Voice timers after reconnect: Home Assistant still runs all %d", k)
	}
	if active > k {
		logf("Voice timers after reconnect: Home Assistant runs %d timers the speaker does not know (set while it was offline): they cannot ring here", active-k)
	}
}

func (v *voiceSat) startVoiceTimer(id, name string, secs int) {
	if secs <= 0 {
		return
	}
	t := v.a.sch.AddTimer(name, secs)
	logSave("timer", v.a.st.Update(func(s *Settings) {
		for i := range s.Timers {
			if s.Timers[i].ID == t.ID {
				s.Timers[i].Voice = id
			}
		}
	}))
}

// dropVoiceTimer nimmt den Timer zur Kennung von Home Assistant heraus (ohne einen klingelnden Timer anzuhalten) und
// liefert seinen Namen.
func (v *voiceSat) dropVoiceTimer(id string) string {
	v.mu.Lock()
	name, paused := v.pausedTimers[id]
	delete(v.pausedTimers, id)
	v.mu.Unlock()
	logSave("timer", v.a.st.Update(func(s *Settings) {
		var keep []Timer
		for _, t := range s.Timers {
			if t.Voice == id {
				if !paused {
					name = t.Name
				}
				continue
			}
			keep = append(keep, t)
		}
		s.Timers = keep
	}))
	return name
}

// SetMuted schaltet das Mikrofon gezielt aus oder an (Home Assistant: Schalter "Mikrofon"); anders als die Aktion
// voice_mute kann ein veralteter Zustand den Schalter nicht umdrehen.
func (v *voiceSat) SetMuted(m bool) error {
	err := v.a.st.Update(func(s *Settings) { s.Voice.Muted = m })
	v.a.emit("settings", nil)
	v.wake()
	return err
}

// sameHost: beide Verbindungen kommen vom selben Rechner (Home Assistant verbindet sich neu, bevor die alte Verbindung
// abgelaufen ist).
func sameHost(a, b net.Addr) bool {
	ha, _, errA := net.SplitHostPort(a.String())
	hb, _, errB := net.SplitHostPort(b.String())
	return errA == nil && errB == nil && ha == hb
}
