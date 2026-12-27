// Lautstärke des Weckers und des Schlummertimers: Anstieg, Ausblenden und Zurückstellen laufen nebeneinander (zweiter
// Wecker, Schlummern, zweimal Stopp). Darum merkt sich eine Stelle die Lautstärke von vorher, und nur wer zuletzt
// begonnen hat, darf sie noch ändern.
package main

import (
	"sync"
	"time"
)

type volClaim struct {
	mu   sync.Mutex // auch während des Setzens gehalten: danach kommt kein Schritt eines Abgelösten mehr
	app  *app
	gen  int
	held bool // jemand verändert sie gerade; base ist die von vorher (-1: unbekannt)
	base int
	back time.Time // wann base zuletzt zurückgestellt wurde
}

// volSettle: so lange nach dem Zurückstellen kann das Gerät noch die alte Lautstärke melden.
const volSettle = 2 * time.Second

// take: ab jetzt darf nur noch der Aufrufer die Lautstärke ändern (bis zum nächsten take oder restore).
func (c *volClaim) take() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	fresh := !c.held && time.Since(c.back) > volSettle
	if fresh || c.base < 0 { // unbekannt (gleich nach dem Start): noch einmal versuchen
		v, _, known := c.app.vol.Get()
		if c.base = v; !known {
			c.base = -1
		}
	}
	c.held = true
	c.gen++
	return c.gen
}

// stop: niemand darf sie mehr ändern; zurückgestellt wird sie mit restoreIf.
func (c *volClaim) stop() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.gen++
	return c.gen
}

// set setzt die Lautstärke; false: der Aufrufer ist abgelöst.
func (c *volClaim) set(gen, v int) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if gen != c.gen {
		return false
	}
	c.app.vol.SetVolume(v)
	return true
}

// restore stellt die Lautstärke von vorher wieder her und löst alle ab.
func (c *volClaim) restore() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.giveBack()
}

// restoreIf: wie restore, aber nur, solange der Aufrufer nicht abgelöst ist.
func (c *volClaim) restoreIf(gen int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if gen == c.gen {
		c.giveBack()
	}
}

func (c *volClaim) giveBack() {
	c.gen++
	if c.held && c.base >= 0 {
		c.app.vol.SetVolume(c.base)
		c.back = time.Now()
	}
	c.held = false
}

// ramp erhöht die Lautstärke schrittweise bis zum Ziel.
func (c *volClaim) ramp(gen, target, secs int) {
	start := min(5, target)
	if !c.set(gen, start) || target <= start {
		return
	}
	iv := max(time.Duration(secs)*time.Second/time.Duration(target-start), 500*time.Millisecond)
	t := time.NewTicker(iv)
	defer t.Stop()
	for v := start + 1; v <= target; v++ {
		<-t.C
		if !c.set(gen, v) {
			return
		}
	}
}

// fade senkt die Lautstärke über secs Sekunden auf 0; false: vorher abgelöst.
func (c *volClaim) fade(gen, secs int) bool {
	v, _, _ := c.app.vol.Get()
	if v <= 0 || secs <= 0 {
		return true
	}
	steps := min(v, 20)
	iv := time.Duration(secs) * time.Second / time.Duration(steps)
	for i := 1; i <= steps; i++ {
		time.Sleep(iv)
		if !c.set(gen, v-v*i/steps) {
			return false
		}
	}
	return true
}
