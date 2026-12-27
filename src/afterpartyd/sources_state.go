package main

// Wer spielt und wer stumm ist, über einen Neustart von afterpartyd hinweg: in /run (tmpfs: nach einem Neustart des
// Geräts beginnt alles neu). Ohne das galten Spotify, AirPlay, Cast und Bluetooth bis zu ihrem nächsten Ereignis als
// still, und was mit Pause oder Schlummertimer stumm war, war wieder zu hören.

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"time"
)

type savedSource struct {
	State, Title, Artist, Album string
	Pid                         int `json:",omitempty"` // Dienst, der Anfang und Ende meldet (eventSources)
}

type savedSources struct {
	S       map[string]savedSource
	Muted   []string
	Held    []string
	Paused  bool
	Claimer string
}

func sourcesFile() string { return filepath.Join(runDir, "afterparty", "sources.json") }

// persist schreibt den Zustand, wenn er sich geändert hat (Run, alle 2 s).
func (h *sourceHub) persist() {
	if h.a.mix == nil {
		return
	}
	v := savedSources{S: map[string]savedSource{}, Muted: h.a.mix.MutedList()}
	h.mu.Lock()
	for n, s := range h.s {
		if s.State != "idle" && n != "radio" && slices.Contains(sourceNames, n) { // was afterpartyd selbst spielt, endet mit ihm
			v.S[n] = savedSource{State: s.State, Title: s.Title, Artist: s.Artist, Album: s.Album, Pid: h.owner[n]}
		}
	}
	for n, on := range h.held {
		if on {
			v.Held = append(v.Held, n)
		}
	}
	slices.Sort(v.Held)
	v.Paused, v.Claimer = h.paused, h.claimer
	b, _ := json.Marshal(v)
	same := bytes.Equal(b, h.saved)
	h.saved = b
	h.mu.Unlock()
	if !same {
		os.MkdirAll(filepath.Dir(sourcesFile()), 0o700)
		logErr("Saving who plays", writePrivate(sourcesFile(), b))
	}
}

func (h *sourceHub) restoreLocked(saved map[string]savedSource) {
	for n, s := range saved {
		if svc := eventSources[n]; svc != "" && (s.Pid <= 0 || readPid(svc) != s.Pid || !pidAlive(s.Pid)) {
			continue // der Dienst ist inzwischen ein anderer
		}
		h.s[n] = &sourceInfo{Name: n, State: s.State, Title: s.Title, Artist: s.Artist, Album: s.Album, Since: h.a.clock()}
		if s.Pid > 0 {
			h.owner[n] = s.Pid
		}
		if n == "spotify" || n == "airplay" {
			h.unsure[n] = h.a.clock()
		}
	}
}

// restore (beim Start, vor dem Mischer): still, ohne die Regeln eines neuen Anfangs.
func (h *sourceHub) restore() {
	b, err := os.ReadFile(sourcesFile())
	var v savedSources
	if err != nil || json.Unmarshal(b, &v) != nil {
		return
	}
	for _, n := range v.Muted {
		h.a.mix.SetMuted(n, true)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.restoreLocked(v.S)
	for _, n := range v.Held {
		h.held[n] = true
	}
	h.paused, h.claimer = v.Paused, v.Claimer
	if c := h.s[h.claimer]; len(v.Muted) > 0 && h.claimer != "" && (c == nil || c.State != "playing") {
		h.releaseAt = h.a.clock().Add(5 * time.Second) // sie endete während des Neustarts
	}
}

// confirm: endete Spotify oder AirPlay während des Neustarts, hat es niemand gehört. Wer danach 10 s lang kein
// Wiedergabegerät offen hat (open), spielt nicht mehr.
func (h *sourceHub) confirm(open map[string]bool) {
	now := h.a.clock()
	var gone []string
	h.mu.Lock()
	for n, since := range h.unsure {
		switch s := h.s[n]; {
		case open[n] || s == nil || s.State != "playing" || s.Since.After(since):
			delete(h.unsure, n)
		case now.Sub(since) >= 10*time.Second:
			delete(h.unsure, n)
			gone = append(gone, n)
		}
	}
	h.mu.Unlock()
	for _, n := range gone {
		logf("Source %s ended during the restart", n)
		h.Update(n, "idle", nil)
	}
}

// heldPlaying: angehaltene Quellen, die noch da sind und sich von hier fortsetzen lassen (Cast nur vom Handy aus).
func (h *sourceHub) heldPlaying() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []string
	for n, on := range h.held {
		if s := h.s[n]; on && n != "cast" && s != nil && s.State != "idle" {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return out
}
