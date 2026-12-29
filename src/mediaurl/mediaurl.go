// Package mediaurl prüft Adressen, bevor sie GStreamer erreichen.
//
// gst-launch-1.0 fügt seine Argumente zu einer Pipeline-Beschreibung zusammen und maskiert dabei nur Leerzeichen
// außerhalb von Anführungszeichen. Ein Tab, ein Zeilenumbruch oder ein Anführungszeichen in "uri=..." hängt also
// weitere Elemente an (Datei schreiben, Mikrofon weiterleiten). Ohne Leerraum, Anführungszeichen, Backslash und
// Steuerzeichen bleibt die Adresse ein einziger Wert.
package mediaurl

import (
	"errors"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxLen: längste Adresse, die abgespielt wird.
const MaxLen = 4096

var (
	errLen    = errors.New("Adresse zu lang")
	errScheme = errors.New("Adresse muss mit http:// oder https:// beginnen")
	errChar   = errors.New("Adresse enthält Leerraum, Anführungszeichen, Backslash oder Steuerzeichen")
	errHost   = errors.New("Adresse ohne Rechner")
)

// Check: nil, wenn die Adresse abgespielt werden darf (http/https, Rechner, keine gefährlichen Zeichen).
func Check(u string) error {
	if len(u) > MaxLen {
		return errLen
	}
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		return errScheme
	}
	if !utf8.ValidString(u) || strings.IndexFunc(u, badRune) >= 0 {
		return errChar
	}
	p, err := url.Parse(u)
	if err != nil || p.Hostname() == "" {
		return errHost
	}
	return nil
}

// badRune: Zeichen, die den Wert in gst-launch beenden oder maskieren.
func badRune(r rune) bool {
	return unicode.IsSpace(r) || unicode.IsControl(r) || r == '"' || r == '\'' || r == '\\' ||
		r == ' ' || r == ' '
}
