package main

import (
	"testing"

	"afterparty/esphomeapi"
)

// "Wake word sensitivity" in Home Assistant: stored, reported, and the detector is loaded again with the new limit.
func TestWakeSensitivity(t *testing.T) {
	wakeDir = testWakeDir(t)
	ta, s := esphomeSetup(t, "")
	v := ta.voice
	words := []string{"hey_jarvis"}
	limit := func() float64 {
		t.Helper()
		ds := v.detectors(words)
		if len(ds) != 1 {
			t.Fatalf("%d detectors: %s", len(ds), v.Status().ErrorEn)
		}
		c, _ := ds[0].Setting()
		return c
	}
	if e := entityStates(s)["wake_sensitivity"]; e != "Slightly sensitive" || limit() != 0.97 {
		t.Fatalf("default: %v, %v", e, limit())
	}
	for _, c := range []struct {
		name string
		want float64
	}{{"Moderately sensitive", 0.92}, {"Very sensitive", 0.83}, {"Slightly sensitive", 0.97}} {
		if v.stale(words) {
			t.Errorf("%s: stale before the change", c.name)
		}
		s.command(&esphomeapi.SelectCommandRequest{Key: esphomeKey("wake_sensitivity"), State: c.name})
		if !v.stale(words) {
			t.Errorf("%s: the recording goes on with the old limit", c.name)
		}
		if got, e := limit(), entityStates(s)["wake_sensitivity"]; got != c.want || e != c.name {
			t.Errorf("%s: limit %v, reported %v", c.name, got, e)
		}
	}
}

// An owner's own model keeps its limit; a built-in one never gets a stricter limit than its own; junk means the default.
func TestWakeSensitivityLimits(t *testing.T) {
	for _, c := range []struct {
		m    wakeModel
		sens string
		want float64
	}{{wakeModel{Source: "user", Cutoff: 0.97}, "very", 0.97}, {wakeModel{Source: "builtin", Cutoff: 0.85}, "moderate", 0.85},
		{wakeModel{Source: "builtin", Cutoff: 0.97}, "junk", 0.97}} {
		if got := c.m.cutoffAt(c.sens); got != c.want {
			t.Errorf("%+v at %q: %v", c.m, c.sens, got)
		}
	}
	v := VoiceSettings{WakeSens: "junk"}
	if err := v.check(); err != nil || v.WakeSens != "" {
		t.Errorf("junk: %v, %q", err, v.WakeSens)
	}
}

// Music drops by 40 dB while listening. A file from before gets that once, unless the owner had set another value.
func TestListeningDuckingMigrates(t *testing.T) {
	for _, c := range []struct{ schema, stored, want int }{{3, 20, 40}, {3, 12, 12}, {3, 0, 0}, {4, 20, 20}} {
		s := defaultSettings()
		s.Schema, s.Voice.DuckDB = c.schema, c.stored
		if got := mergeDefaults(s); got.Voice.DuckDB != c.want || got.Schema != settingsSchema {
			t.Errorf("schema %d with %d dB: %d dB, schema %d", c.schema, c.stored, got.Voice.DuckDB, got.Schema)
		}
	}
}

// An announcement during a conversation neither raises the music nor brings it back when it ends.
func TestAnnouncementDuringConversationKeepsMusicDown(t *testing.T) {
	x := &mixSync{kick: make(chan struct{}, 1)}
	for i, c := range []struct {
		do   func()
		want int
	}{{func() { x.DuckVoice(40) }, 40}, {func() { x.Duck(15) }, 40}, {func() { x.Duck(0) }, 40}, {func() { x.Duck(15) }, 40},
		{func() { x.DuckVoice(0) }, 15}, {func() { x.Duck(0) }, 0}} {
		if c.do(); x.target("sendspin") != softvolForDB(c.want) {
			t.Errorf("step %d: %d, want %d dB down", i, x.target("sendspin"), c.want)
		}
	}
}
