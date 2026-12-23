package main

import (
	"math"
	"strings"
	"sync"
	"time"
)

// Auslöser Taste: die Reset-Taste lange halten. Die Tasten melden keinen Druck und kein Loslassen, sondern nur, was
// der Mikrocontroller daraus macht (mcu-interface, FORK_NOTES.md): einen kurzen Druck oder, einmal, den langen Druck
// ("reset-long"). Darauf beginnt ein Countdown auf dem Leuchtring (rot, leert sich); jede Taste bricht ihn ab, nach
// dessen Ende beginnt das Löschen. Ein kurzer Druck der Reset-Taste kommt über die Sperre des Hersteller-Programms
// (targets/invoke/target.sh, vendor_reset_off) als Taste "reset" an und tut, was dort eingestellt ist.
//
// Gegen eine klemmende oder prellende Taste: weitere lange Drücke während des Countdowns zählen nicht (weder neu
// noch vorzeitig), Prellen erzeugt kurze Drücke und bricht damit nur ab. Ein langer Druck in den ersten 2 Minuten
// nach dem Start von afterpartyd gilt als klemmende Taste (sie war beim Start schon gedrückt): ignoriert, bis die
// Taste einmal kurz gedrückt wurde. So wird aus einer klemmenden Taste keine Schleife aus Löschen und Neustart.

const (
	holdCountdown  = 5 * time.Second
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
}

func newEraseHold(long string, start time.Time) *eraseHold {
	return &eraseHold{long: long, short: strings.TrimSuffix(long, "-long"), start: start}
}

// holdResult: was ein Tastenereignis bewirkt hat.
type holdResult int

const (
	holdPass    holdResult = iota // keine Wirkung, normal als Taste behandeln
	holdArmed                     // Countdown begonnen
	holdCancel                    // Countdown abgebrochen (das Ereignis zählt nicht als Taste)
	holdIgnored                   // gehört zum Halten, aber ohne Wirkung (wiederholt, klemmend, Löschen läuft)
	holdStuck                     // erster langer Druck kurz nach dem Start: ab jetzt als klemmend
)

func (h *eraseHold) press(now time.Time, name string) holdResult {
	h.mu.Lock()
	defer h.mu.Unlock()
	switch {
	case h.fired:
		return holdIgnored
	case name == h.long && now.Sub(h.start) < holdStartGuard:
		if h.stuck {
			return holdIgnored
		}
		h.stuck = true
		return holdStuck
	case name == h.long && (h.stuck || !h.armed.IsZero()):
		return holdIgnored
	case name == h.long:
		h.armed = now
		return holdArmed
	}
	if name == h.short {
		h.stuck = false // die Taste wurde losgelassen und neu gedrückt
	}
	if !h.armed.IsZero() {
		h.armed = time.Time{}
		return holdCancel
	}
	return holdPass
}

// due: Countdown abgelaufen (genau einmal true).
func (h *eraseHold) due(now time.Time) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.fired || h.armed.IsZero() || now.Sub(h.armed) < holdCountdown {
		return false
	}
	h.fired = true
	return true
}

// left: verbleibender Anteil des Countdowns (1 ... 0); running=false ohne Countdown. Nach dem Auslösen 0 und true.
func (h *eraseHold) left(now time.Time) (frac float64, running bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.fired {
		return 0, true
	}
	if h.armed.IsZero() {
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

// holdButton: aus onButton. true = das Ereignis gehört dem Countdown und ist keine normale Taste.
func (a *app) holdButton(name string) bool {
	h := a.hold
	if h == nil {
		return false
	}
	switch h.press(time.Now(), name) {
	case holdArmed:
		if err := buttonGuard(); err != nil {
			h.abort()
			logf("%s: reset button hold not accepted: %v", eraseLabelEn, err)
			return true
		}
		logf("%s: reset button held, %d s countdown on the light ring (press any button to cancel)", eraseLabelEn, int(holdCountdown.Seconds()))
		time.AfterFunc(holdCountdown, func() { a.holdDue(h) })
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

func (a *app) holdDue(h *eraseHold) {
	if !h.due(time.Now()) {
		return
	}
	if err := buttonGuard(); err != nil { // noch einmal: zwischen Halten und Auslösen geändert?
		logf("%s: not started: %v", eraseLabelEn, err)
		h.abort()
		return
	}
	if err := a.startErase("button"); err != nil {
		logf("%s: not started: %v", eraseLabelEn, err)
		h.abort()
	}
}

// eraseScene: der Countdown auf dem Leuchtring. Rot und pulsierend, leert sich im Uhrzeigersinn; nach dem Ende
// ganz rot, bis afterpartyd beendet wird. Vor allem anderen, auch vor den Anzeigen der Hersteller-Software.
func (a *app) eraseScene(now time.Time, fr *ringFrame) bool {
	if a.hold == nil {
		return false
	}
	frac, on := a.hold.left(now)
	if !on {
		return false
	}
	lit, pulse := float64(vizLEDs), 1.0
	if frac > 0 {
		lit = math.Ceil(frac * vizLEDs)
		pulse = 0.55 + 0.45*math.Abs(math.Cos(math.Pi*float64(now.UnixMilli()%1000)/1000))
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
