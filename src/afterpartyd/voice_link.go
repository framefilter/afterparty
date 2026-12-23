package main

// voiceLink: die Verbindung zu Home Assistant, über die der Satellit spricht (ESPHome-API, esphome_voice.go; in Tests
// eine Attrappe).
type voiceLink interface {
	sendAudio(data []byte, ms int64) error // Mikrofon, 16 kHz, 16 bit, mono
	startRun(phrase string) error          // Pipeline ab der Spracherkennung; phrase: Aktivierungswort ("" = Taste)
	detected(name string)                  // Aktivierungswort auf dem Gerät erkannt (vor startRun)
	endRun()                               // Pipeline abbrechen, falls sie noch läuft (Frist, Fehler)
	close()
	String() string
}
