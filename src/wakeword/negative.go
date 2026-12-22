package wakeword

import (
	_ "embed"
	"encoding/binary"
)

// speech.wav: fremde Sprache (16 kHz, mono, 16 bit) für die Prüfung fremder Modelle: darauf darf kein Modell anschlagen.
//
//go:embed testdata/speech.wav
var speechWav []byte

// NegativeSpeech: Samples von speech.wav (ohne den 44-Byte-Kopf).
func NegativeSpeech() []int16 {
	b := speechWav[min(44, len(speechWav)):]
	s := make([]int16, len(b)/2)
	for i := range s {
		s[i] = int16(binary.LittleEndian.Uint16(b[2*i:]))
	}
	return s
}
