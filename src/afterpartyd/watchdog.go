package main

import (
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// Hardware-Watchdog (Aufruf vom Hook: afterpartyd -watchdog <Lebenszeichen-Datei> [-watchdog-dev /dev/watchdog]).
// Öffnet den Watchdog, setzt die Frist auf 60 s und füttert ihn alle 5 s - aber nur, solange der Hook lebt: Er schreibt
// bei jedem Durchlauf (alle 30 s) die Laufzeit des Geräts in die Datei. Ist das Lebenszeichen älter als wdMaxAge, hört
// das Füttern auf und das Gerät startet nach der Frist neu. Bei SIGTERM (Watchdog ausgeschaltet) wird er mit dem
// Zeichen "V" ordentlich geschlossen (magic close), damit kein Neustart folgt.
// Aufschub: Klingelt gerade ein Wecker oder Timer oder spricht jemand mit dem Sprachassistenten (afterpartyd meldet
// das alle 5 s in $AFTERPARTY_RUN/afterparty-busy), füttert er trotz hängendem Hook weiter, höchstens wdMaxDefer
// Sekunden ab dem Hängen. Hängt afterpartyd selbst, veraltet die Meldung und der Neustart kommt wie sonst.

const (
	wdiocKeepalive  = 0x80045705 // _IOR('W', 5, int)
	wdiocSetTimeout = 0xc0045706 // _IOWR('W', 6, int)
	wdTimeout       = 60
	wdMaxAge        = 300 // on a speaker, a pass of the hook has taken over 200 s and then recovered
	wdMaxDefer      = 600 // höchstens 10 Minuten Aufschub
	wdBusyAge       = 20  // Meldung von afterpartyd höchstens so alt
)

// wdState: Entscheidung je Takt (füttern oder nicht), mit dem Beginn des Hängens (Laufzeit, 0 = Hook lebt).
type wdState struct {
	alive, busy, uptime string
	staleSince          int
	starving, deferring bool
}

// step: ein Takt mit Protokollzeile beim Wechsel. Beginnt das Aushungern (Neustart in wdTimeout s), schreibt er den
// Merker quiet-boot (leiser Start danach, hook.sh); lebt der Hook wieder, fällt er weg.
func (w *wdState) step() (feed bool, msg string) {
	marker := filepath.Join(dataDir, "quiet-boot")
	ok, why := w.decide()
	switch {
	case ok && why != "":
		if !w.deferring {
			msg = fmt.Sprintf("Watchdog: no sign of life from the hook, restart deferred while %s is active (at most %d s)", why, wdMaxDefer)
		}
		w.deferring = true
		return true, msg
	case ok:
		if w.starving || w.deferring {
			msg = "Watchdog: hook alive again"
			os.Remove(marker)
		}
		w.starving, w.deferring = false, false
		return true, msg
	case !w.starving:
		os.WriteFile(marker, nil, 0o644)
		w.starving, w.deferring = true, false
		return false, fmt.Sprintf("Watchdog: no sign of life from the hook - device restarts in %d s", wdTimeout)
	}
	return false, ""
}

// decide: füttern? why: Grund des Aufschubs ("" = Hook lebt oder kein Aufschub).
func (w *wdState) decide() (feed bool, why string) {
	if heartbeatFresh(w.alive, w.uptime) {
		w.staleSince = 0
		return true, ""
	}
	now, ok := readUptime(w.uptime)
	if !ok {
		return false, ""
	}
	if w.staleSince == 0 {
		w.staleSince = now
	}
	b, err := os.ReadFile(w.busy)
	if err != nil {
		return false, ""
	}
	f := strings.Fields(string(b))
	if len(f) == 0 {
		return false, ""
	}
	t, err := strconv.Atoi(f[0])
	if err != nil || now-t > wdBusyAge || now < t || now-w.staleSince > wdMaxDefer {
		return false, ""
	}
	if why = strings.Join(f[1:], " "); why == "" {
		why = "busy"
	}
	return true, why
}

func readUptime(path string) (int, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	f := strings.Fields(string(b))
	if len(f) == 0 {
		return 0, false
	}
	v, err := strconv.Atoi(strings.SplitN(f[0], ".", 2)[0])
	return v, err == nil
}

// heartbeatFresh: Lebenszeichen höchstens wdMaxAge Sekunden alt (gemessen an der Laufzeit, unabhängig von der Uhr).
func heartbeatFresh(alive, uptime string) bool {
	hb, ok1 := readUptime(alive)
	now, ok2 := readUptime(uptime)
	return ok1 && ok2 && now-hb <= wdMaxAge && now >= hb
}

func runWatchdog(alive, dev string) {
	log.SetFlags(log.LstdFlags)
	f, err := os.OpenFile(dev, os.O_WRONLY, 0)
	if err != nil {
		log.Fatalf("Watchdog %s: %v", dev, englishErr{err})
	}
	t := int32(wdTimeout)
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), wdiocSetTimeout, uintptr(unsafe.Pointer(&t))); e != 0 {
		logf("Watchdog: cannot set timeout (%v), device default applies", e)
	} else {
		logf("Watchdog: on, restarts the speaker %d s after it stops being fed", t)
	}
	feed := func() {
		if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), wdiocKeepalive, 0); e != 0 {
			f.Write([]byte{'.'})
		}
	}
	feed()
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGTERM, syscall.SIGINT)
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	w := &wdState{alive: alive, busy: filepath.Join(runDir, "afterparty-busy"), uptime: "/proc/uptime"}
	for {
		select {
		case <-sig:
			f.Write([]byte{'V'})
			f.Close()
			logf("Watchdog closed cleanly")
			return
		case <-tick.C:
			ok, msg := w.step()
			if msg != "" {
				logf("%s", msg)
			}
			if ok {
				feed()
			}
		}
	}
}
