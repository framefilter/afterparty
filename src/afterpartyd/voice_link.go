package main

import (
	"net"
	"sync"
	"time"
)

// Verbindung des Sprachassistenten zu Home Assistant: Wyoming (voice.go) oder ESPHome-API (esphome_voice.go).

type wyConn struct {
	c  net.Conn
	mu sync.Mutex
}

func (w *wyConn) send(typ string, data map[string]any, payload []byte) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.c.SetWriteDeadline(time.Now().Add(5 * time.Second))
	return writeWyoming(w.c, typ, data, payload)
}

// voiceLink: die Verbindung zu Home Assistant, über die der Satellit spricht (Wyoming oder ESPHome-API).
type voiceLink interface {
	sendAudio(data []byte, ms int64) error // Mikrofon, 16 kHz, 16 bit, mono
	startRun(phrase string) error          // Pipeline ab der Spracherkennung; phrase: Aktivierungswort ("" = Taste)
	detected(name string)                  // Aktivierungswort auf dem Gerät erkannt (vor startRun)
	endRun()                               // Pipeline abbrechen, falls sie noch läuft (Frist, Fehler)
	close()
	String() string
}

func (w *wyConn) sendAudio(data []byte, ms int64) error {
	return w.send("audio-chunk", map[string]any{"rate": micRate, "width": 2, "channels": 1, "timestamp": ms}, data)
}
func (w *wyConn) startRun(string) error { return runPipeline(w, "asr") }
func (w *wyConn) detected(name string) {
	w.send("detection", map[string]any{"name": name, "timestamp": time.Now().UnixMilli()}, nil)
}
func (w *wyConn) endRun()        {} // Wyoming: Home Assistant beendet die Pipeline selbst
func (w *wyConn) close()         { w.c.Close() }
func (w *wyConn) String() string { return w.c.RemoteAddr().String() }
