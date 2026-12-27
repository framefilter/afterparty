package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"time"
)

// The vendor software keeps its own microphone mute for the mic button and shows it on the ring, but afterparty_mic does
// not pass through it: the ring said "muted" while we kept listening. It has no call to set that mute and no event for it.
// It leaves two traces: a file that exists while muted (it restores the mute from it after a restart) and the ALSA switch
// "mic" (OFF = muted). After every press ours takes that state.

// vendorMicSpec: where the vendor software keeps its microphone mute.
type vendorMicSpec struct {
	saved func() (bool, error) // from its file: also valid before it runs
	live  func() (bool, error) // from its switch
	again func(func())         // calls back after every new connection to it: presses in between were missed
}

// muted: either one says so. Only both together turn the microphone on.
func (m *vendorMicSpec) muted() (bool, error) {
	if s, err := m.saved(); err != nil || s {
		return s, err
	}
	return m.live()
}

// micFollowWait: when to read after a press; the vendor software writes at about the same time.
var micFollowWait = []time.Duration{150 * time.Millisecond, 500 * time.Millisecond, 1500 * time.Millisecond, 3 * time.Second}

func fileExists(path string) (bool, error) {
	_, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// switchMuted reads the playback switch of an ALSA control ("  : values=on,on"): off = muted.
func switchMuted(card, name string) (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "amixer", "-c", card, "cget", "iface=MIXER,name="+name).Output()
	if err != nil {
		return false, err
	}
	return parseSwitchMuted(string(out))
}

func parseSwitchMuted(out string) (bool, error) {
	_, v, ok := strings.Cut(out, ": values=")
	switch v = strings.TrimSpace(v); {
	case ok && (v == "on" || v == "on,on"):
		return false, nil
	case ok && strings.Contains(v, "off"):
		return true, nil
	}
	return false, errors.New("no switch value")
}

// followMic: after a press of the mic button (also one that something else used, such as cancelling the countdown, and
// also while the voice assistant is off). Without an answer the microphone goes off: better off by mistake than on.
func (a *app) followMic(name string) {
	if n, _ := pressed(name, ""); n != "mic" || hw.vendorMic == nil || a.voice == nil {
		return
	}
	press := a.micPress.Add(1)
	a.later(func() {
		t0 := time.Now()
		last, on := a.st.Voice().Muted, false
		for i, w := range micFollowWait {
			time.Sleep(time.Until(t0.Add(w)))
			if i == 0 {
				last = a.st.Voice().Muted // what the press itself or anything before it did
			}
			m, err := hw.vendorMic.muted()
			if a.micPress.Load() != press || a.st.Voice().Muted != last {
				return // a newer press, or changed since by Home Assistant or the page: that one counts, not this reading
			}
			if err != nil {
				logf("Microphone: the speaker's own mute cannot be read: %v", err)
			}
			if m = m || err != nil; !m && !on {
				on = true // on only when the next reading agrees: this one can be from before the press took effect
				continue
			}
			on, last = !m, m
			a.setMic(m)
		}
	})
}

func (a *app) setMic(muted bool) {
	if a.st.Voice().Muted == muted {
		return
	}
	logf("Microphone: %s (as on the speaker)", map[bool]string{true: "off", false: "on"}[muted])
	logSave("mute", a.voice.SetMuted(muted))
}

// watchVendorMic, before the first recording.
func (a *app) watchVendorMic() {
	a.micAtStart()
	if hw.vendorMic != nil && hw.vendorMic.again != nil {
		hw.vendorMic.again(a.micAtStart)
	}
}

// micAtStart: muted on the speaker before we started (an update, a restart) stays off. Never
// turns it on. Only the file: the vendor software may not have set its switch yet.
func (a *app) micAtStart() {
	if hw.vendorMic == nil {
		return
	}
	if m, err := hw.vendorMic.saved(); err != nil || m {
		a.setMic(true)
	}
}
