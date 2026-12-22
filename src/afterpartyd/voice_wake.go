	"time"
// wakeStops: Das Aktivierungswort beendet einen klingelnden Timer, ohne zuzuhören (wie ESPHome-Sprachgeräte); eine
// Durchsage unterbricht es samt den wartenden, dann hört der Lautsprecher zu. true: nur gestoppt.
func (v *voiceSat) wakeStops() bool {
	if v.a.sch != nil && v.a.sch.DismissTimer() {
		logf("Voice assistant: wake word stopped the ringing timer")
		return true
	}
	if v.a.ann != nil && v.a.ann.Interrupt(3*time.Second) {
		logf("Voice assistant: wake word interrupted the announcement")
	}
	return false
}

