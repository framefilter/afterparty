package main

import (
	"fmt"
	"math"
	"strings"
	"time"

	"afterparty/wakeword"
)

// hearing writes down what the microphone and the wake word models made of a stretch in which the speaker did not answer:
// how close the word came, and whether there was sound at all. Numbers only, never sound. Used by the recording loop alone.
type hearing struct {
	minute    int64     // the running one (Unix minutes)
	loud      []float64 // loudest block (RMS, dBFS) of each minute, the running one last; NaN: no recording
	zeroSince time.Time // only digital silence since then
	zeroSaid  bool
	near      map[string]nearHit
	quiet     time.Time // the end of a word that was heard does not count as another one
	hour      time.Time
	said      int
	left      int // not written down since the last line (hearPerHour)
}

type nearHit struct {
	p  float64
	at time.Time
}

const (
	hearMinutes = 10
	hearNear    = 0.5 // from this mean on the model took the sound for something like the word
	hearPerHour = 30  // a television may come close all evening
	hearZero    = 10 * time.Second
)

// block: levels of one recorded block.
func (h *hearing) block(now time.Time, rms, peak float64) {
	m := now.Unix() / 60
	if h.loud == nil || m-h.minute > hearMinutes || m < h.minute {
		h.loud, h.minute = []float64{math.NaN()}, m
	}
	for ; h.minute < m; h.minute++ {
		h.loud = append(h.loud, math.NaN())
	}
	h.loud = h.loud[max(0, len(h.loud)-hearMinutes):]
	if l := &h.loud[len(h.loud)-1]; math.IsNaN(*l) || rms > *l {
		*l = rms
	}
	switch {
	case peak > -120: // levelS16 says so only for a block of zeros
		if h.zeroSaid {
			h.say(now, fmt.Sprintf("the microphone delivers sound again, after %d s of digital silence", int(now.Sub(h.zeroSince).Seconds())))
		}
		h.zeroSince, h.zeroSaid = time.Time{}, false
	case h.zeroSince.IsZero():
		h.zeroSince = now
	case !h.zeroSaid && now.Sub(h.zeroSince) >= hearZero:
		h.zeroSaid = true
		h.say(now, "the microphone delivers only digital silence")
	}
}

// start: a new recording. What was going on when the last one ended says nothing about this one; the minutes stay.
func (h *hearing) start() { h.near, h.zeroSince, h.zeroSaid = nil, time.Time{}, false }

// skip: blocks of a test are not written down.
func (h *hearing) skip(dets []*wakeword.Detector) {
	h.near = nil
	for _, d := range dets {
		d.TakePeak()
	}
}

// levels: the last minutes for the log, oldest first.
func (h *hearing) levels() string {
	out := make([]string, len(h.loud))
	for i, l := range h.loud {
		if out[i] = "-"; !math.IsNaN(l) {
			out[i] = fmt.Sprintf("%.0f", l)
		}
	}
	return "loudest per minute in dB: " + strings.Join(out, " ")
}

// words: after every block that went to the models; hit is the one that heard its word.
func (h *hearing) words(now time.Time, dets []*wakeword.Detector, hit *wakeword.Detector) {
	if hit != nil {
		h.near, h.quiet = nil, now.Add(2*time.Second)
	}
	for _, d := range dets {
		p := d.TakePeak()
		if now.Before(h.quiet) {
			continue
		}
		n := h.near[d.Name]
		switch {
		case p >= hearNear:
			if h.near == nil {
				h.near = map[string]nearHit{}
			}
			h.near[d.Name] = nearHit{max(n.p, p), now}
		case n.p > 0 && now.Sub(n.at) > 500*time.Millisecond:
			delete(h.near, d.Name)
			h.sayNear(now, d, n.p)
		}
	}
}

func (h *hearing) sayNear(now time.Time, d *wakeword.Detector, p float64) {
	c, _ := d.Setting()
	h.say(now, fmt.Sprintf("wake word almost heard (%s, peak %.2f, cutoff %.2f; %s)", d.Name, p, c, h.levels()))
}

// say: hearPerHour lines at most.
func (h *hearing) say(now time.Time, text string) {
	if now.Sub(h.hour) >= time.Hour || now.Before(h.hour) {
		h.hour, h.said = now, 0
	}
	if h.said >= hearPerHour {
		h.left++
		return
	}
	h.said++
	if h.left > 0 {
		text += fmt.Sprintf(" (%d more lines like this left out before)", h.left)
		h.left = 0
	}
	logf("Voice assistant: %s", text)
}
