// Lautstärke des Weckers und des Schlummertimers: Anstieg, Ausblenden und Zurückstellen laufen nebeneinander (zweiter
// Wecker, Schlummern, zweimal Stopp). Darum merkt sich eine Stelle die Lautstärke von vorher, und nur wer zuletzt
// begonnen hat, darf sie noch ändern.
package main

import (
	"encoding/json"
	"os"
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
	file string    // base über einen Neustart ("": nicht merken)
}

// volRetry: Abstand der Versuche, die Lautstärke zurückzustellen.
var volRetry = time.Second

// busWait: so lange brauchen btagent und castrecv höchstens, bis sie nach einem Neustart wieder zuhören.
var busWait = 16 * time.Second

type savedVolume struct {
	Volume int
	Sleep  bool `json:",omitempty"` // der Schlummertimer blendete aus
}

// save (mu gehalten): base merken, damit ein Neustart mitten im Ausblenden den Lautsprecher nicht leise lässt.
func (c *volClaim) save(sleep bool) {
	if c.file == "" || c.base < 0 {
		return
	}
	b, _ := json.Marshal(savedVolume{Volume: c.base, Sleep: sleep})
	logErr("Saving the volume", writePrivate(c.file, b))
}

// load (beim Start): war vor dem Neustart jemand dabei, die Lautstärke zu ändern, gilt die von vorher noch.
func (c *volClaim) load() (sleep bool) {
	b, err := os.ReadFile(c.file)
	var v savedVolume
	if err != nil || json.Unmarshal(b, &v) != nil || v.Volume < 0 || v.Volume > 100 {
		return false
	}
	c.mu.Lock()
	c.base, c.held = v.Volume, true
	c.mu.Unlock()
	return v.Sleep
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
	if !c.held {
		c.held = true
		c.save(false)
	}
	c.gen++
	return c.gen
}

// takeSleep: take für den Schlummertimer; nach einem Neustart wird er zu Ende geführt.
func (c *volClaim) takeSleep() int {
	gen := c.take()
	c.mu.Lock()
	defer c.mu.Unlock()
	if gen == c.gen {
		c.save(true)
	}
	return gen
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
		if err := c.app.vol.SetVolume(c.base); err != nil { // Dienst des Herstellers noch nicht da: später noch einmal
			go c.retry(c.gen)
			return
		}
		c.back = time.Now()
	}
	if c.held && c.file != "" {
		os.Remove(c.file)
	}
	c.held = false
}

func (c *volClaim) retry(gen int) {
	time.Sleep(volRetry)
	c.restoreIf(gen)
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

// finishVolume (beim Start, nach restoreAlarms): die Lautstärke von vor dem Neustart zurückstellen, sobald das Gerät seine
// kennt; klingelt ein Wecker weiter, tut es dessen Ende. sleeping: erst den Schlummertimer zu Ende führen.
func (s *scheduler) finishVolume(sleeping bool) {
	s.vol.mu.Lock()
	gen, held := s.vol.gen, s.vol.held
	s.vol.mu.Unlock()
	if !held || s.State().State == "ringing" {
		return
	}
	for i := 0; i < 180; i++ {
		if _, _, known := s.app.vol.Get(); known {
			break
		}
		time.Sleep(time.Second)
	}
	if sleeping {
		for t0 := time.Now(); s.app.bus.listeners() < 2 && time.Since(t0) < busWait; {
			time.Sleep(100 * time.Millisecond)
		}
		s.vol.mu.Lock()
		still := gen == s.vol.gen
		s.vol.mu.Unlock()
		if !still { // inzwischen klingelt ein Wecker
			return
		}
		logf("Sleep timer: finished after the restart")
		s.app.src.StopAll()
	}
	s.vol.restoreIf(gen)
}
