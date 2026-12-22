package main

// Kein Sendspin-Pairing-Token im Protokoll: er ist ein dauerhaftes Geheimnis (wer ihn hat, koppelt einen Server
// ohne Bestätigung). Alle Ausgaben des Pakets log gehen durch redactingWriter, gleich woher der Text kommt.

import (
	"io"
	"regexp"
)

// pairingTokenRE: "SP:" und mindestens 32 Buchstaben oder Ziffern. Heute Versionsziffer und RFC-4648-base32
// (Version 0: 103 Zeichen, Version 1: 39); ältere Fassungen nutzten ein anderes Alphabet (auch 0, 1, 8, 9), daher
// nicht enger.
var pairingTokenRE = regexp.MustCompile(`SP:[0-9A-Za-z]{32,}`)

type redactingWriter struct{ w io.Writer }

// Write: log schreibt jede Zeile mit einem Aufruf; die Länge des Originals zurück, sonst hielte log das für einen
// Fehler.
func (r redactingWriter) Write(p []byte) (int, error) {
	if pairingTokenRE.Match(p) {
		if _, err := r.w.Write(pairingTokenRE.ReplaceAll(p, []byte("SP:<redacted>"))); err != nil {
			return 0, err
		}
		return len(p), nil
	}
	return r.w.Write(p)
}
