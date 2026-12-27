package main

import (
	"math"
	"sync"
	"time"

	"afterparty/esphomeapi"
)

// Mediaplayer der ESPHome-API. Home Assistant schickt Adressen (play_media, Durchsagen) über seinen ffmpeg-Proxy im
// angegebenen Format (FLAC 48 kHz); afterpartyd lädt sie selbst (PlayFetched). Pause hält die Wiedergabe an (ein
// Stream lässt sich nicht anhalten), Play setzt fort: den zuletzt gespielten Sender oder die Adresse von Home
// Assistant von vorn.

type mediaState struct {
	mu     sync.Mutex
	ha     bool   // die laufende Wiedergabe kam von Home Assistant (play_media)
	url    string // ihre Adresse
	paused bool
	held   []string  // mit Pause angehaltene andere Quellen (sourceHub.Hold)
	at     time.Time // wann angehalten
}

// played: es spielt wieder etwas, das nach der Pause begann (oder sie überdauert hat): die Pause ist vorbei. Sonst
// bliebe der Mediaplayer nach dessen Ende auf "paused". Gleich nach der Pause melden Handy und Cast noch "playing".
func (m *mediaState) played(since, now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.paused && (since.After(m.at) || now.Sub(m.at) > 5*time.Second) {
		m.paused, m.held = false, nil
	}
}

func (m *mediaState) set(ha bool, url string) {
	m.mu.Lock()
	m.ha, m.url, m.paused, m.held = ha, url, false, nil
	m.mu.Unlock()
}

const espMediaName = "Home Assistant" // Name der Wiedergabe von play_media

const espMediaFeatures = esphomeapi.MediaFeaturePause | esphomeapi.MediaFeaturePlay | esphomeapi.MediaFeatureStop |
	esphomeapi.MediaFeatureVolumeSet | esphomeapi.MediaFeatureVolumeMute | esphomeapi.MediaFeatureVolumeStep |
	esphomeapi.MediaFeaturePlayMedia | esphomeapi.MediaFeatureBrowse | esphomeapi.MediaFeatureAnnounce

func (s *esphomeSvc) mediaEntity() espEntity {
	return espEntity{info: &esphomeapi.ListEntitiesMediaPlayerResponse{ObjectID: "speaker", Key: esphomeKey("speaker"),
		SupportsPause: true, FeatureFlags: espMediaFeatures, SupportedFormats: []esphomeapi.MediaPlayerSupportedFormat{
			{Format: "flac", SampleRate: 48000, NumChannels: 2, Purpose: esphomeapi.FormatPurposeDefault, SampleBytes: 2},
			{Format: "flac", SampleRate: 48000, NumChannels: 1, Purpose: esphomeapi.FormatPurposeAnnouncement, SampleBytes: 2},
		}}, state: s.mediaStateMsg}
}

// volUnknownWait: so lange nach dem Start wartet der Mediaplayer auf die Lautstärke des Geräts, statt 0 % zu melden.
const volUnknownWait = 3 * time.Minute

func (s *esphomeSvc) mediaStateMsg() esphomeapi.Message {
	vol, muted, known := s.a.vol.Get()
	if !known && time.Since(s.started) < volUnknownWait {
		return nil
	}
	st := &esphomeapi.MediaPlayerStateResponse{Key: esphomeKey("speaker"), State: s.playState(),
		Volume: float32(vol) / 100, Muted: muted}
	return st
}

func (s *esphomeSvc) playState() uint32 {
	if s.a.ann != nil {
		if k, _, _, _ := s.a.ann.pl.Info(); k != "" {
			return esphomeapi.MediaStatePlaying // "Durchsage" kennt Home Assistant nicht; ESPHome meldet es ebenso
		}
	}
	if k, _, st, _ := s.a.pl.Info(); k != "" && st != "idle" {
		if k != "timer" && k != "alarm" { // ein Ton dazwischen beendet die Pause nicht
			s.media.played(time.Time{}, s.a.clock())
		}
		return esphomeapi.MediaStatePlaying
	}
	for _, src := range s.a.src.List() {
		if src.State == "playing" && !src.Muted { // stumm: angehalten (Hold) oder von einer anderen verdrängt
			s.media.played(src.Since, s.a.clock())
			return esphomeapi.MediaStatePlaying
		}
	}
	s.media.mu.Lock()
	defer s.media.mu.Unlock()
	if s.media.paused {
		return esphomeapi.MediaStatePaused
	}
	return esphomeapi.MediaStateIdle
}

func (s *esphomeSvc) mediaCommand(m *esphomeapi.MediaPlayerCommandRequest) {
	if m.Key != esphomeKey("speaker") {
		return
	}
	if m.HasVolume {
		logErr("ESPHome: volume", s.a.vol.SetVolume(clamp(int(math.Round(float64(m.Volume)*100)), 0, 100)))
	}
	if m.HasMediaURL {
		s.playMedia(m.MediaURL, m.HasAnnouncement && m.Announcement)
	}
	if !m.HasCommand {
		return
	}
	switch m.Command {
	case esphomeapi.MediaCommandPlay:
		s.resume()
	case esphomeapi.MediaCommandPause:
		s.pause()
	case esphomeapi.MediaCommandToggle:
		if s.playState() == esphomeapi.MediaStatePlaying {
			s.pause()
		} else {
			s.resume()
		}
	case esphomeapi.MediaCommandStop:
		s.media.set(false, "")
		s.a.RadioStop()
		s.a.src.Hold()
	case esphomeapi.MediaCommandMute, esphomeapi.MediaCommandUnmute:
		logErr("ESPHome: mute", s.a.vol.SetMute(m.Command == esphomeapi.MediaCommandMute))
	case esphomeapi.MediaCommandVolumeUp:
		logErr("ESPHome: volume", s.a.vol.Adjust(5))
	case esphomeapi.MediaCommandVolumeDown:
		logErr("ESPHome: volume", s.a.vol.Adjust(-5))
	}
}

// playMedia: Durchsage (über den Ansager, Musik wird abgesenkt) oder Wiedergabe wie ein Sender.
func (s *esphomeSvc) playMedia(url string, announce bool) {
	if err := checkMediaURL(url); err != nil {
		logf("ESPHome API: address refused: %v", err)
		return
	}
	if announce {
		go func() {
			logErr("ESPHome: announcement", s.a.ann.PlayWait(announceReq{URL: url, Name: "Home Assistant", fetch: true}))
		}()
		return
	}
	s.media.set(true, url)
	logErr("ESPHome: mute", s.a.vol.SetMute(false))
	s.a.pl.PlayFetched("radio", espMediaName, url)
}

// pause: hält an, was der Player spielt (Sender oder Adresse von Home Assistant), sonst die anderen Quellen (Hold);
// Play setzt es fort.
func (s *esphomeSvc) pause() {
	k, name, _, _ := s.a.pl.Info()
	if k != "radio" {
		if held := s.a.src.Hold(); len(held) > 0 {
			s.media.mu.Lock()
			s.media.held, s.media.paused, s.media.at = held, true, s.a.clock()
			s.media.mu.Unlock()
		}
		return
	}
	s.a.RadioStop()
	s.media.mu.Lock()
	s.media.ha = s.media.ha && name == espMediaName // seitdem ein Sender aus der Oberfläche: der zählt
	s.media.paused, s.media.at = true, s.a.clock()
	s.media.mu.Unlock()
}

func (s *esphomeSvc) resume() {
	if s.playState() == esphomeapi.MediaStatePlaying {
		return
	}
	s.media.mu.Lock()
	ha, url, held := s.media.ha && s.media.paused, s.media.url, s.media.held
	s.media.held = nil
	s.media.mu.Unlock()
	if len(held) == 0 && !ha {
		held = s.a.src.heldPlaying() // vor einem Neustart angehalten
	}
	if len(held) > 0 {
		s.media.mu.Lock()
		s.media.paused = false
		s.media.mu.Unlock()
		s.a.src.Release(held)
		return
	}
	if ha && url != "" {
		s.playMedia(url, false)
		return
	}
	s.media.set(false, "")
	logErr("ESPHome: station", s.a.RadioPlay(s.a.RadioIndex()))
}
