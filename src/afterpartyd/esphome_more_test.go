package main

import (
	"slices"
	"testing"

	"afterparty/esphomeapi"
)

// Was früher nur MQTT bot, gibt es über ESPHome: "Läuft gerade", Timer starten und zählen, Zustand des Weckers,
// WLAN-Verlust, Start des Geräts, Klingel und Piepton, Tastendrücke als Ereignisse.
func TestESPHomeFormerMQTTEntities(t *testing.T) {
	ta, s := esphomeSetup(t, "")
	c := esphomeDial(t, s)
	ids, keys := listEntities(t, c)
	want := map[uint16][]string{18: {"media_title", "media_artist", "alarm_state", "last_boot"},
		16: {"running_timers", "wifi_loss"}, 49: {"start_timer"}, 61: {"bell", "beep"},
		107: {"button_mic", "button_play", "button_mute", "button_bluetooth", "button_reset"}}
	for typ, w := range want {
		for _, id := range w {
			if !slices.Contains(ids[typ], id) {
				t.Errorf("Entität %s (Typ %d) fehlt: %v", id, typ, ids[typ])
			}
		}
	}
	// das Drehrad ist die Lautstärke (Mediaplayer), kein Ereignis bei jeder Raste
	if slices.Contains(ids[107], "button_volumeup") {
		t.Error("Drehrad als Ereignis")
	}
	c.Send(&esphomeapi.SubscribeStatesRequest{})
	text := map[uint32]string{}
	for _, ok := text[keys["alarm_state"]]; !ok; _, ok = text[keys["alarm_state"]] {
		var st esphomeapi.TextSensorStateResponse
		esphomeapi.Unmarshal(expectMsg(t, c, 27), &st)
		text[st.Key] = st.State
	}
	if text[keys["alarm_state"]] != "idle" {
		t.Errorf("Wecker-Zustand %q", text[keys["alarm_state"]])
	}

	c.Send(&esphomeapi.NumberCommandRequest{Key: keys["start_timer"], State: 5})
	if !waitFor(func() bool { tm := ta.st.Snapshot().Timers; return len(tm) == 1 && tm[0].Total == 300 }) {
		t.Fatalf("Timer nicht gestellt: %+v", ta.st.Snapshot().Timers)
	}
	for {
		var st esphomeapi.SensorStateResponse
		esphomeapi.Unmarshal(expectMsg(t, c, 25), &st)
		if st.Key == keys["running_timers"] && st.State == 1 {
			break
		}
	}

	ta.app.runButton("mic", "double", ta.st.Snapshot())
	var ev esphomeapi.EventResponse
	esphomeapi.Unmarshal(expectMsg(t, c, 108), &ev)
	if ev.Key != keys["button_mic"] || ev.EventType != "double" {
		t.Fatalf("Ereignis %+v", ev)
	}

	c.Send(&esphomeapi.ButtonCommandRequest{Key: keys["bell"]})
	waitChime(t, ta)
}

type unknownVol struct{ *fakeVol }

func (unknownVol) Get() (int, bool, bool) { return 0, false, false }

func TestMediaVolumeUnknownIsNotZero(t *testing.T) {
	ta := newTestApp(t, "2026-10-01 20:00:00")
	s := newESPHome(ta.app)
	ta.app.vol = unknownVol{ta.vol}
	for _, m := range s.stateList() {
		if _, ok := m.(*esphomeapi.MediaPlayerStateResponse); ok {
			t.Fatal("0 % gemeldet, obwohl unbekannt")
		}
	}
	ta.app.vol = ta.vol
	if m, ok := s.mediaStateMsg().(*esphomeapi.MediaPlayerStateResponse); !ok || m.Volume != 0.3 {
		t.Fatalf("%+v", m)
	}
}

// Nach der Pause spielt etwas Neues und endet: nicht mehr "paused".
func TestPausedEndsWithNextMusic(t *testing.T) {
	ta, _ := sendspinApp(t, nil)
	s := newESPHome(ta.app)
	s.pause()
	ta.src.Update("sendspin", "idle", nil)
	if s.playState() != esphomeapi.MediaStatePaused {
		t.Fatal("nicht paused")
	}
	ta.at("2026-10-01 22:00:20")
	ta.pl.PlayTone("timer", "Tee", toneAlarm, true)
	s.playState()
	ta.pl.Stop()
	if s.playState() != esphomeapi.MediaStatePaused {
		t.Fatal("ein Timer hat die Pause beendet")
	}
	ta.src.Update("sendspin", "playing", nil)
	if s.playState() != esphomeapi.MediaStatePlaying {
		t.Fatal("spielt nicht")
	}
	ta.src.Update("sendspin", "idle", nil)
	if s.playState() != esphomeapi.MediaStateIdle {
		t.Fatal("bleibt auf paused")
	}
}

func TestLastBootWaitsForClock(t *testing.T) {
	ta := newTestApp(t, "1970-01-01 00:05:00")
	s := newESPHome(ta.app)
	ta.app.sysFn = func() sysStatus { return sysStatus{UptimeSecs: 60} }
	if v, ok := s.lastBoot(); ok {
		t.Fatal(v)
	}
	ta.at("2026-12-27 10:00:00")
	if v, ok := s.lastBoot(); !ok || v[:4] != "2026" {
		t.Fatal(v, ok)
	}
}

func TestRenamed(t *testing.T) {
	ta := newTestApp(t, "2026-10-01 20:00:00")
	s := newESPHome(ta.app)
	if s.renamed() {
		t.Fatal("beim Start")
	}
	ta.cfg.Set(map[string]string{"DEVICE_NAME": "Neu"})
	if !s.renamed() || s.renamed() {
		t.Fatal("neuer Name nicht genau einmal bemerkt")
	}
}
