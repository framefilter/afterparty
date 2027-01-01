package main

import (
	"hash/fnv"
	"math"
	"strconv"
	"time"

	"afterparty/esphomeapi"
)

// Entitäten der ESPHome-API: Lautsprecher, Sprachassistent, Leuchtring, Sensoren, Knöpfe und Updates.

type espEntity struct {
	info  esphomeapi.Message        // ListEntities…Response
	state func() esphomeapi.Message // nil: ohne Zustand (Knöpfe)
}

// esphomeKey: fester Schlüssel einer Entität aus ihrer Kennung.
func esphomeKey(id string) uint32 {
	h := fnv.New32a()
	h.Write([]byte(id))
	return h.Sum32()
}

// espButtons: Knöpfe -> Aktion (app.Do) bzw. eigene Behandlung (listen, restart).
var espButtons = []struct{ id, name, icon, action string }{
	{"briefing", "Briefing", "mdi:newspaper-variant-outline", "briefing"},
	{"stop_all", "Stop all", "mdi:stop-circle-outline", "stop_all"},
	{"chime", "Chime", "mdi:bell-ring-outline", "chime"},
	{"listen", "Listen", "mdi:microphone-message", ""},
	{"alarm_stop", "Alarm stop", "mdi:alarm-off", "alarm_stop"},
	{"alarm_snooze", "Alarm snooze", "mdi:alarm-snooze", "alarm_snooze"},
	{"timer_dismiss", "Timer dismiss", "mdi:timer-off-outline", "timer_dismiss"},
	{"timers_cancel", "Cancel timers", "mdi:timer-cancel-outline", "timers_cancel"},
	{"bell", "Door bell", "mdi:doorbell", ""},
	{"beep", "Beep", "mdi:volume-high", ""},
	{"restart", "Restart", "", ""},
}

func (s *esphomeSvc) entities() []espEntity {
	out := []espEntity{s.mediaEntity(), s.radioEntity(),
		// wie beim Home Assistant Voice PE; dessen Einrichtung sucht einen Schalter mit "mute" im Namen
		{info: &esphomeapi.ListEntitiesSwitchResponse{ObjectID: "mute", Key: esphomeKey("mute"), Name: "Mute",
			Icon: "mdi:microphone-off", EntityCategory: esphomeapi.CategoryConfig}, state: s.muteState},
		{info: &esphomeapi.ListEntitiesSwitchResponse{ObjectID: "bluetooth_pairing", Key: esphomeKey("bluetooth_pairing"),
			Name: "Bluetooth pairing", Icon: "mdi:bluetooth-connect", EntityCategory: esphomeapi.CategoryConfig}, state: s.pairState},
		{info: &esphomeapi.ListEntitiesNumberResponse{ObjectID: "sleep_timer", Key: esphomeKey("sleep_timer"), Name: "Sleep timer",
			Icon: "mdi:sleep", MinValue: 0, MaxValue: 180, Step: 5, UnitOfMeasurement: "min", Mode: esphomeapi.NumberModeBox},
			state: s.sleepState},
	}
	if exists, _ := s.a.bluetoothGroup(); exists {
		out = append(out, espEntity{info: &esphomeapi.ListEntitiesSwitchResponse{ObjectID: "bluetooth",
			Key: esphomeKey("bluetooth"), Name: "Bluetooth", Icon: "mdi:bluetooth"}, state: s.btState})
	}
	out = append(out, s.serviceEntities()...)
	out = append(out, s.settingEntities()...)
	if s.a.page != nil {
		out = append(out, s.webPageEntities()...)
	}
	out = append(out, s.sensorEntities()...)
	out = append(out, s.moreEntities()...)
	out = append(out, s.updateEntities()...)
	if hw.StartSound != nil {
		out = append(out, s.startSoundEntity())
	}
	if hw.has("ring") {
		out = append(out, s.lightEntity())
	}
	for _, b := range espButtons {
		info := &esphomeapi.ListEntitiesButtonResponse{ObjectID: b.id, Key: esphomeKey(b.id), Name: b.name, Icon: b.icon}
		if b.id == "restart" {
			info.DeviceClass, info.EntityCategory = "restart", esphomeapi.CategoryConfig
		}
		out = append(out, espEntity{info: info})
	}
	return out
}

func (s *esphomeSvc) sensorEntities() []espEntity {
	return []espEntity{
		{info: &esphomeapi.ListEntitiesSensorResponse{ObjectID: "wifi_signal", Key: esphomeKey("wifi_signal"), Name: "Wi-Fi signal",
			UnitOfMeasurement: "dBm", DeviceClass: "signal_strength", StateClass: esphomeapi.StateClassMeasurement,
			EntityCategory: esphomeapi.CategoryDiagnostic}, state: func() esphomeapi.Message {
			r := orZero(s.a.wifiFn).RSSI
			return &esphomeapi.SensorStateResponse{Key: esphomeKey("wifi_signal"), State: float32(r), MissingState: r == 0}
		}},
		{info: &esphomeapi.ListEntitiesSensorResponse{ObjectID: "soc_temperature", Key: esphomeKey("soc_temperature"),
			Name: "SoC temperature", UnitOfMeasurement: "°C", AccuracyDecimals: 1, DeviceClass: "temperature",
			StateClass: esphomeapi.StateClassMeasurement, EntityCategory: esphomeapi.CategoryDiagnostic}, state: func() esphomeapi.Message {
			t := orZero(s.a.sysFn).TempC
			return &esphomeapi.SensorStateResponse{Key: esphomeKey("soc_temperature"), State: float32(t), MissingState: t == 0}
		}},
		{info: &esphomeapi.ListEntitiesTextSensorResponse{ObjectID: "active_source", Key: esphomeKey("active_source"),
			Name: "Active source", Icon: "mdi:music-box-multiple"}, state: func() esphomeapi.Message {
			a := s.a.src.Active()
			if a == "" {
				a = "none"
			}
			return &esphomeapi.TextSensorStateResponse{Key: esphomeKey("active_source"), State: a}
		}},
		{info: &esphomeapi.ListEntitiesTextSensorResponse{ObjectID: "next_alarm", Key: esphomeKey("next_alarm"), Name: "Next alarm",
			DeviceClass: "timestamp", Icon: "mdi:alarm"}, state: func() esphomeapi.Message {
			t, _ := s.a.sch.NextAlarm()
			st := &esphomeapi.TextSensorStateResponse{Key: esphomeKey("next_alarm"), MissingState: t.IsZero()}
			if !t.IsZero() {
				st.State = t.Format(time.RFC3339)
			}
			return st
		}},
	}
}

func (s *esphomeSvc) muteState() esphomeapi.Message {
	return &esphomeapi.SwitchStateResponse{Key: esphomeKey("mute"), State: s.a.st.Voice().Muted}
}

func (s *esphomeSvc) pairState() esphomeapi.Message {
	return &esphomeapi.SwitchStateResponse{Key: esphomeKey("bluetooth_pairing"), State: orZero(s.a.btFn).Open}
}

func (s *esphomeSvc) btState() esphomeapi.Message {
	_, on := s.a.bluetoothGroup()
	return &esphomeapi.SwitchStateResponse{Key: esphomeKey("bluetooth"), State: on}
}

func (s *esphomeSvc) sleepState() esphomeapi.Message {
	return &esphomeapi.NumberStateResponse{Key: esphomeKey("sleep_timer"), State: float32((s.a.sch.SleepRemaining() + 59) / 60)}
}

// ---- Radiosender (Auswahl) ----

// radioOptions: Sendernamen; doppelte bekommen die Nummer dazu (Auswahl muss eindeutig sein).
func (s *esphomeSvc) radioOptions() []string {
	seen := map[string]bool{}
	var out []string
	for i, r := range s.a.st.Snapshot().Radio {
		n := r.Name
		if n == "" || seen[n] {
			n += " (" + strconv.Itoa(i+1) + ")"
		}
		seen[n] = true
		out = append(out, n)
	}
	return out
}

func (s *esphomeSvc) radioEntity() espEntity {
	return espEntity{info: &esphomeapi.ListEntitiesSelectResponse{ObjectID: "radio_station", Key: esphomeKey("radio_station"),
		Name: "Radio station", Icon: "mdi:radio", Options: s.radioOptions()}, state: func() esphomeapi.Message {
		st := &esphomeapi.SelectStateResponse{Key: esphomeKey("radio_station"), MissingState: true}
		radio := s.a.st.Snapshot().Radio
		if k, name, _, _ := s.a.pl.Info(); k == "radio" {
			if opts, i := s.radioOptions(), s.a.RadioIndex(); i >= 0 && i < len(opts) && radio[i].Name == name {
				st.State, st.MissingState = opts[i], false
			}
		}
		return st
	}}
}

// ---- Leuchtring (Licht) ----

// ringModes: Modi des Rings (Viz.Mode) zu den Effekten in Home Assistant, in derselben Reihenfolge.
var ringModes = []string{"static", "spectrum", "level", "pulse"}

var espEffects = []string{"Static", "Spectrum", "Level", "Pulse"} // in der Reihenfolge von ringModes

func (s *esphomeSvc) lightEntity() espEntity {
	return espEntity{info: &esphomeapi.ListEntitiesLightResponse{ObjectID: "light_ring", Key: esphomeKey("light_ring"),
		Name: "Light ring", SupportedColorModes: []uint32{esphomeapi.ColorModeRGB}, Effects: espEffects}, state: s.lightState}
}

func (s *esphomeSvc) lightState() esphomeapi.Message {
	v := s.a.st.Viz()
	c := [3]float64{1, 1, 1}
	if v.Color == "custom" {
		c = [3]float64{float64(v.RGB[0]) / 255, float64(v.RGB[1]) / 255, float64(v.RGB[2]) / 255}
	} else if x, ok := vizColors[v.Color]; ok && v.Color != "rainbow" {
		c = x
	}
	st := &esphomeapi.LightStateResponse{Key: esphomeKey("light_ring"), State: v.Mode != "off", Brightness: float32(v.Brightness) / 100,
		ColorMode: esphomeapi.ColorModeRGB, ColorBrightness: 1, Red: float32(c[0]), Green: float32(c[1]), Blue: float32(c[2])}
	if i := indexOf(ringModes, v.Mode); i >= 0 {
		st.Effect = espEffects[i]
	}
	return st
}

func (s *esphomeSvc) lightCommand(m *esphomeapi.LightCommandRequest) {
	logSave("light ring", s.a.st.Update(func(st *Settings) {
		v := &st.Viz
		if m.HasState && !m.State {
			v.Mode = "off"
			return
		}
		if i := indexOf(espEffects, m.Effect); m.HasEffect && i >= 0 {
			v.Mode = ringModes[i]
		} else if v.Mode == "off" {
			v.Mode = "static"
		}
		if m.HasBrightness {
			v.Brightness = clamp(int(math.Round(float64(m.Brightness)*100)), vizMinBright, vizMaxBright)
		}
		if m.HasRGB {
			v.Color, v.RGB = "custom", [3]int{unit255(m.Red), unit255(m.Green), unit255(m.Blue)}
		}
	}))
	s.a.emit("settings", nil)
}

func unit255(f float32) int { return clamp(int(math.Round(float64(f)*255)), 0, 255) }

func indexOf(list []string, x string) int {
	for i, v := range list {
		if v == x {
			return i
		}
	}
	return -1
}

// ---- Befehle ----

// command: erst die Einstellungen, dann alles Übrige.
func (s *esphomeSvc) command(m esphomeapi.Message) {
	if !s.settingCommand(m) {
		s.deviceCommand(m)
	}
}

func (s *esphomeSvc) deviceCommand(m esphomeapi.Message) {
	if s.updateControl(m) {
		return
	}
	switch m := m.(type) {
	case *esphomeapi.MediaPlayerCommandRequest:
		s.mediaCommand(m)
	case *esphomeapi.SwitchCommandRequest:
		s.switchCommand(m)
	case *esphomeapi.LightCommandRequest:
		if m.Key == esphomeKey("light_ring") && hw.has("ring") {
			s.lightCommand(m)
		}
	case *esphomeapi.SelectCommandRequest:
		if s.startSoundCommand(m) {
			return
		}
		if i := indexOf(s.radioOptions(), m.State); m.Key == esphomeKey("radio_station") && i >= 0 {
			s.media.set(false, "")
			logErr("ESPHome: station", s.a.RadioPlay(i))
		}
	case *esphomeapi.NumberCommandRequest:
		if m.Key == esphomeKey("sleep_timer") {
			s.a.sch.SetSleep(clamp(int(math.Round(float64(m.State))), 0, 180))
		} else if m.Key == esphomeKey("start_timer") {
			s.startTimer(m)
		}
	case *esphomeapi.ButtonCommandRequest:
		s.button(m.Key)
	}
}

func (s *esphomeSvc) switchCommand(m *esphomeapi.SwitchCommandRequest) {
	switch m.Key {
	case esphomeKey("mute"):
		if s.a.voice != nil {
			logSave("mute", s.a.voice.SetMuted(m.State))
			return
		}
		logSave("mute", s.a.st.Update(func(st *Settings) { st.Voice.Muted = m.State }))
		s.a.emit("settings", nil)
	case esphomeKey("bluetooth_pairing"):
		act := pairClose
		if m.State {
			act = pairOpen
		}
		logErr("ESPHome: pairing", s.a.Pair(act))
	case esphomeKey("web_page"):
		if s.a.page != nil {
			logErr("ESPHome: web page", s.a.page.Set(m.State))
			s.a.emit("settings", nil)
		}
	case esphomeKey("bluetooth"):
		logErr("ESPHome: Bluetooth", s.a.setServiceGroup("bluetooth", m.State))
	default:
		s.serviceCommand(m)
	}
}

func (s *esphomeSvc) button(key uint32) {
	if key == esphomeKey("web_page_new_password") && s.a.page != nil {
		logErr("ESPHome: web page", s.a.page.NewPassword())
		s.a.emit("settings", nil)
	}
	for _, b := range espButtons {
		if esphomeKey(b.id) != key {
			continue
		}
		switch {
		case b.id == "bell" || b.id == "beep":
			logErr("ESPHome: "+b.id, s.a.ann.Play(announceReq{Tone: b.id}))
		case b.id == "listen" && s.a.voice != nil:
			logErr("ESPHome: listen", s.a.voice.PushToTalk())
		case b.id == "restart":
			logf("ESPHome API: restarting afterpartyd at the request of Home Assistant")
			go func() {
				time.Sleep(500 * time.Millisecond) // Antwort und Protokoll noch hinaus
				logErr("Restart", restartService("afterpartyd"))
			}()
		case b.action != "":
			logErr("ESPHome: "+b.id, s.a.Do(b.action))
		}
	}
}

func logErr(what string, err error) {
	if err != nil {
		logf("%s: %v", what, err)
	}
}
