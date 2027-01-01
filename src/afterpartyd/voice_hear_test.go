package main

import (
	"bytes"
	"encoding/binary"
	"log"
	"os"
	"strings"
	"testing"
	"time"

	"afterparty/wakeword"
)

func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var b bytes.Buffer
	log.SetOutput(&b)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	return &b
}

// Digital silence is written down once, with its end and length; a quiet room is not silence.
func TestHearingDigitalSilence(t *testing.T) {
	out, h, now := captureLog(t), &hearing{}, time.Unix(1_800_000_000, 0)
	feed := func(d time.Duration, rms float64) {
		for end := now.Add(d); now.Before(end); now = now.Add(64 * time.Millisecond) {
			h.block(now, rms, rms)
		}
	}
	feed(5*time.Minute, -88)
	feed(9*time.Second, -120)
	feed(time.Second, -60)
	if out.Len() > 0 {
		t.Fatalf("too early: %s", out)
	}
	feed(2*time.Minute, -120)
	feed(time.Second, -60)
	if s := out.String(); strings.Count(s, "only digital silence") != 1 || !strings.Contains(s, "again, after 120 s") {
		t.Errorf("%s", s)
	}
	if l := h.levels(); !strings.Contains(l, "-88") || !strings.Contains(l, "-120") {
		t.Errorf("the silent minute is missing: %s", l)
	}
}

// Ten minutes at most; a minute without a recording shows as "-".
func TestHearingLevels(t *testing.T) {
	h, now := &hearing{}, time.Unix(1_800_000_000, 0)
	h.block(now, -50, -40)
	h.block(now.Add(time.Second), -30, -20)
	h.block(now.Add(2*time.Minute), -40, -30)
	if l := h.levels(); !strings.HasSuffix(l, ": -30 - -40") {
		t.Errorf("%s", l)
	}
	for i := range 30 {
		h.block(now.Add(time.Duration(3+i)*time.Minute), -40, -30)
	}
	if n := len(h.loud); n != hearMinutes {
		t.Errorf("%d minutes", n)
	}
	h.block(now.Add(24*time.Hour), -20, -10)
	if l := h.levels(); !strings.HasSuffix(l, ": -20") {
		t.Errorf("after a day: %s", l)
	}
}

// The repository's own "Hey Jarvis" with a limit it does not reach is "almost heard"; with the normal one it is heard, and its
// end is not taken for a second one.
func TestHearingAlmost(t *testing.T) {
	model, err := os.ReadFile("../wakeword/testdata/hey_jarvis.tflite")
	if err != nil {
		t.Fatal(err)
	}
	wav, err := os.ReadFile("../wakeword/testdata/hey_jarvis_1.wav")
	if err != nil {
		t.Fatal(err)
	}
	s := make([]int16, 2*wakeword.SampleRate)
	for b := wav[44:]; len(b) > 1; b = b[2:] {
		s = append(s, int16(binary.LittleEndian.Uint16(b)))
	}
	s = append(s, make([]int16, 3*wakeword.SampleRate)...)
	run := func(cutoff float64, window int) (hits int, text string) {
		d, err := wakeword.NewDetector("hey_jarvis", model, cutoff, window)
		if err != nil {
			t.Fatal(err)
		}
		out, g, h, now := captureLog(t), wakeword.NewGroup(d), &hearing{}, time.Unix(1_800_000_000, 0)
		for i := 0; i+1024 <= len(s); i += 1024 {
			hit, _ := g.Feed(s[i : i+1024])
			if hit != nil {
				hits++
			}
			h.words(now, g.Dets, hit)
			now = now.Add(64 * time.Millisecond)
		}
		return hits, out.String()
	}
	if hits, text := run(0.99, 40); hits != 0 || strings.Count(text, "almost heard (hey_jarvis, peak 0.") != 1 {
		t.Errorf("out of reach: %d hits, %q", hits, text)
	}
	if hits, text := run(0.92, 5); hits != 1 || text != "" {
		t.Errorf("heard: %d hits, %q", hits, text)
	}
}

// A television that comes close all the time does not fill the log.
func TestHearingPerHour(t *testing.T) {
	model, _ := os.ReadFile("../wakeword/testdata/hey_jarvis.tflite")
	d, err := wakeword.NewDetector("hey_jarvis", model, 0.97, 5)
	if err != nil {
		t.Fatal(err)
	}
	out, h, now := captureLog(t), &hearing{}, time.Unix(1_800_000_000, 0)
	for range 50 {
		h.sayNear(now, d, 0.8)
	}
	if n := strings.Count(out.String(), "almost heard"); n != hearPerHour {
		t.Errorf("%d lines", n)
	}
	if h.sayNear(now.Add(time.Hour), d, 0.8); !strings.Contains(out.String(), "20 more lines") {
		t.Error("the rest is not counted")
	}
}

// Silence before a pause (muted, Home Assistant away) is not counted on, and a test leaves nothing behind for afterwards.
func TestHearingStartsAfresh(t *testing.T) {
	out, h, now := captureLog(t), &hearing{}, time.Unix(1_800_000_000, 0)
	h.block(now, -120, -120)
	h.start()
	h.block(now.Add(time.Hour), -120, -120)
	h.block(now.Add(time.Hour+time.Second), -60, -50)
	h.near = map[string]nearHit{"hey_jarvis": {0.9, now}}
	h.skip(nil)
	if h.near != nil || out.Len() > 0 {
		t.Errorf("%v %s", h.near, out)
	}
}
