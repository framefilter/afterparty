package main

import (
	"testing"
	"time"

	"afterparty/esphomeapi"
)

// busTap: Ereignisse des Busses mitlesen (wie btagent und castrecv).
func busTap(ta *testApp) func() []busEvent {
	c := make(chan busEvent, 32)
	b := ta.bus
	b.mu.Lock()
	b.subs[-1] = c
	b.mu.Unlock()
	return func() []busEvent {
		var out []busEvent
		for {
			select {
			case e := <-c:
				out = append(out, e)
			case <-time.After(50 * time.Millisecond):
				return out
			}
		}
	}
}

func sawBT(evs []busEvent, action string) bool {
	for _, e := range evs {
		if m, ok := e.Data.(map[string]string); ok && e.Name == "bt-control" && m["action"] == action {
			return true
		}
	}
	return false
}

func mediaCmd(s *esphomeSvc, cmd uint32) {
	s.mediaCommand(&esphomeapi.MediaPlayerCommandRequest{Key: esphomeKey("speaker"), HasCommand: true, Command: cmd})
}

// Pause und Stopp aus Home Assistant halten auch Spotify, AirPlay und Bluetooth an, nicht nur das Webradio: Bluetooth
// über das Handy (AVRCP), die anderen ohne Steuerweg stumm, bis Play sie freigibt oder sie neu beginnen.
func TestESPHomePauseOtherSources(t *testing.T) {
	ta, s := esphomeSetup(t, "")
	ta.src.Update("spotify", "playing", nil)
	mediaCmd(s, esphomeapi.MediaCommandPause)
	if !ta.mix.Muted("spotify") || s.playState() != esphomeapi.MediaStatePaused {
		t.Fatalf("Pause bei Spotify: stumm %v, Zustand %d", ta.mix.MutedList(), s.playState())
	}
	mediaCmd(s, esphomeapi.MediaCommandPlay)
	if ta.mix.Muted("spotify") || s.playState() != esphomeapi.MediaStatePlaying {
		t.Fatalf("Play: stumm %v, Zustand %d", ta.mix.MutedList(), s.playState())
	}
	mediaCmd(s, esphomeapi.MediaCommandToggle)
	if !ta.mix.Muted("spotify") {
		t.Fatal("Umschalten hält Spotify nicht an")
	}
	mediaCmd(s, esphomeapi.MediaCommandToggle)
	ta.src.Update("spotify", "idle", nil)

	tap := busTap(ta)
	ta.src.Update("bluetooth", "playing", nil)
	tap()
	mediaCmd(s, esphomeapi.MediaCommandPause)
	if !sawBT(tap(), "pause") {
		t.Fatal("Bluetooth nicht angehalten")
	}
	ta.src.Update("bluetooth", "paused", nil)
	mediaCmd(s, esphomeapi.MediaCommandPlay)
	if !sawBT(tap(), "play") {
		t.Fatal("Bluetooth nicht fortgesetzt")
	}
	ta.src.Update("bluetooth", "idle", nil)

	ta.src.Update("airplay", "playing", nil)
	mediaCmd(s, esphomeapi.MediaCommandStop)
	if !ta.mix.Muted("airplay") || s.playState() != esphomeapi.MediaStateIdle {
		t.Fatalf("Stopp bei AirPlay: stumm %v, Zustand %d", ta.mix.MutedList(), s.playState())
	}
}
