package main

import (
	"math"
	"strings"
	"sync"
	"time"
)

// Auslöser Taste: die Reset-Taste lange halten, dann einmal kurz drücken. Die Tasten melden keinen Druck und kein
// Loslassen, sondern nur, was der Mikrocontroller daraus macht (mcu-interface, FORK_NOTES.md): einen kurzen Druck oder,
// einmal, den langen Druck ("reset-long"). Der lange Druck kommt über WAMP, den auf dem Gerät jedes Programm
// vortäuschen kann (erase_proof.go); er startet nur den Countdown auf dem Leuchtring (rot, leert sich). Danach blinkt
// der Ring 30 Sekunden lang rot: Erst ein kurzer Druck der Reset-Taste, der nachweislich vom Gerät kommt, löst das
// Löschen aus. Jede andere Taste bricht ab, ebenso das Ende der 30 Sekunden. Ein kurzer Druck der Reset-Taste während
// des Countdowns zählt nicht (vielleicht das Loslassen). Sonst kommt der kurze Druck über die Sperre des
// Hersteller-Programms (targets/invoke/target.sh, vendor_reset_off) als Taste "reset" an und tut, was dort eingestellt ist.
//
// Nach einem Abbruch oder dem Ablauf der 30 Sekunden beginnt 2 Minuten lang kein neuer Countdown: Ein vorgetäuschter
// langer Druck kann den Ring so nicht dauernd blinken lassen.
//
// Gegen eine klemmende oder prellende Taste: weitere lange Drücke zählen nicht (weder neu noch vorzeitig). Ein langer
// Druck in den ersten 2 Minuten nach dem Start von afterpartyd gilt als klemmende Taste (sie war beim Start schon
// gedrückt): ignoriert, bis die Taste einmal kurz gedrückt wurde.

const (
	holdCountdown  = 5 * time.Second
	holdConfirm    = 30 * time.Second // nach dem Countdown: so lange auf den bestätigenden kurzen Druck warten
	holdCooldown   = 2 * time.Minute  // nach Abbruch oder Ablauf: so lange kein neuer Countdown
	holdStartGuard = 2 * time.Minute
)

type eraseHold struct {
	mu    sync.Mutex
	long  string    // Name des langen Drucks ("reset-long")
	short string    // derselben Taste kurz ("reset")
	start time.Time // Start von afterpartyd
	armed time.Time // Countdown läuft seit (Null: nicht)
	stuck bool
	fired bool
	quiet time.Time // bis dahin kein neuer Countdown (nach Abbruch oder Ablauf)
}

func newEraseHold(long string, start time.Time) *eraseHold {
	return &eraseHold{long: long, short: strings.TrimSuffix(long, "-long"), start: start}
}

// holdResult: was ein Tastenereignis bewirkt hat.
type holdResult int

const (
	holdPass      holdResult = iota // keine Wirkung, normal als Taste behandeln
	holdArmed                       // Countdown begonnen
	holdCancel                      // abgebrochen (das Ereignis zählt nicht als Taste)
	holdIgnored                     // gehört zum Halten, aber ohne Wirkung (wiederholt, klemmend, Löschen läuft)
	holdStuck                       // erster langer Druck kurz nach dem Start: ab jetzt als klemmend
	holdConfirmed                   // kurzer Druck nach dem Countdown: löschen, wenn er vom Gerät kommt
)

func (h *eraseHold) press(now time.Time, name string) holdResult {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.fired {
		return holdIgnored
	}
	if name == h.long {
		return h.longPress(now)
	}
	h.expire(now)
	if name == h.short {
		h.stuck = false // die Taste wurde losgelassen und neu gedrückt
		switch {
		case h.armed.IsZero():
			return holdPass
		case now.Sub(h.armed) < holdCountdown:
			return holdIgnored
		}
		return holdConfirmed
	}
	if !h.armed.IsZero() {
		h.armed, h.quiet = time.Time{}, now.Add(holdCooldown)
		return holdCancel
	}
	return holdPass
}

// expire: Wartezeit ohne Bestätigung vorbei: zurück, und 2 Minuten lang kein neuer Countdown.
func (h *eraseHold) expire(now time.Time) {
	if end := h.armed.Add(holdCountdown + holdConfirm); !h.armed.IsZero() && now.After(end) {
		h.armed, h.quiet = time.Time{}, end.Add(holdCooldown)
	}
}

func (h *eraseHold) longPress(now time.Time) holdResult {
	h.expire(now)
	switch {
	case now.Sub(h.start) < holdStartGuard && !h.stuck:
		h.stuck = true
		return holdStuck
	case h.stuck || !h.armed.IsZero() || now.Before(h.quiet):
		return holdIgnored
	}
	h.armed = now
	return holdArmed
}

// fire: der bestätigende Druck vom Gerät (pressed: seine Zeit) fiel in die Wartezeit nach dem Countdown, nicht davor
// (genau einmal true).
func (h *eraseHold) fire(now, pressed time.Time) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	open := h.armed.Add(holdCountdown)
	if h.fired || h.armed.IsZero() || pressed.Before(open) || now.Before(open) || now.Sub(h.armed) > holdCountdown+holdConfirm {
		return false
	}
	h.fired = true
	return true
}

// left: verbleibender Anteil des Countdowns (1 ... 0); running=false ohne Countdown. In der Wartezeit danach und nach
// dem Auslösen 0 und true.
func (h *eraseHold) left(now time.Time) (frac float64, running bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.fired {
		return 0, true
	}
	if h.armed.IsZero() || now.Sub(h.armed) > holdCountdown+holdConfirm {
		return 0, false
	}
	return clamp01(1 - float64(now.Sub(h.armed))/float64(holdCountdown)), true
}

// abort: Löschen ließ sich nicht beginnen (Update läuft ...): zurück in den Ruhezustand.
func (h *eraseHold) abort() {
	h.mu.Lock()
	h.armed, h.fired = time.Time{}, false
	h.mu.Unlock()
}

// holdButton: aus onButton. true = das Ereignis gehört dem Halten und ist keine normale Taste.
func (a *app) holdButton(name string, pr pressProof) bool {
	h := a.hold
	if h == nil {
		return false
	}
	now := time.Now()
	switch h.press(now, name) {
	case holdArmed:
		logf("%s: reset button held, %d s countdown on the light ring; then press the reset button briefly to confirm (any other button cancels)", eraseLabelEn, int(holdCountdown.Seconds()))
		return true
	case holdConfirmed:
		a.holdConfirmed(h, now, pr)
		return true
	case holdCancel:
		logf("%s: cancelled (button %s)", eraseLabelEn, name)
		return true
	case holdStuck:
		logf("%s: reset button held right after the start, ignored until it is pressed briefly (stuck button?)", eraseLabelEn)
		return true
	case holdIgnored:
		return true
	}
	return false
}

func (a *app) holdConfirmed(h *eraseHold, now time.Time, pr pressProof) {
	if !pr.ok() {
		logf("%s: confirmation not accepted: %v", eraseLabelEn, pr.err)
		return
	}
	if !h.fire(now, pr.at) {
		logf("%s: confirmation not accepted: the press came before the countdown had run down", eraseLabelEn)
		return
	}
	if err := a.startErase("button"); err != nil {
		logf("%s: not started: %v", eraseLabelEn, err)
		h.abort()
	}
}

// waiting: Countdown abgelaufen, der bestätigende Druck steht aus.
func (h *eraseHold) waiting(now time.Time) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	d := now.Sub(h.armed)
	return !h.fired && !h.armed.IsZero() && d >= holdCountdown && d <= holdCountdown+holdConfirm
}

// eraseScene: der Countdown auf dem Leuchtring. Rot und pulsierend, leert sich im Uhrzeigersinn; danach blinkt er
// ganz rot, bis die Reset-Taste kurz gedrückt wird, dann ganz rot, bis afterpartyd beendet wird. Vor allem anderen,
// auch vor den Anzeigen der Hersteller-Software.
func (a *app) eraseScene(now time.Time, fr *ringFrame) bool {
	if a.hold == nil {
		return false
	}
	frac, on := a.hold.left(now)
	if !on {
		return false
	}
	lit, pulse := float64(vizLEDs), 1.0
	switch {
	case frac > 0:
		lit = math.Ceil(frac * vizLEDs)
		pulse = 0.55 + 0.45*math.Abs(math.Cos(math.Pi*float64(now.UnixMilli()%1000)/1000))
	case a.hold.waiting(now) && now.UnixMilli()/400%2 == 1:
		lit = 0
	}
	rot := a.st.Viz().Rotate
	for i := 0; i < vizLEDs; i++ {
		p := ((i+rot)%vizLEDs + vizLEDs) % vizLEDs
		fr[p] = [3]byte{}
		if float64(i) < lit {
			fr[p] = [3]byte{byte(math.Round(200 * pulse)), 0, 0}
		}
	}
	return true
}
