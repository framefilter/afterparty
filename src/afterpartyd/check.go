package main

import (
	"strings"

	"afterparty/mediaurl"
)

// isHTTPURL: Adresse beginnt mit http:// oder https:// (Dienste, Kalender, Feeds).
func isHTTPURL(u string) bool {
	return strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://")
}

// isMediaURL: Adresse darf abgespielt werden (Streams, Dateien; geht an GStreamer, siehe mediaurl).
func isMediaURL(u string) bool {
	return mediaurl.Check(u) == nil
}

// mediaURLEn: englische Fassungen der Meldungen von mediaurl.Check (das Paket meldet nur deutsch).
var mediaURLEn = map[string]string{
	"Adresse zu lang": "address too long",
	"Adresse muss mit http:// oder https:// beginnen":                           "address must start with http:// or https://",
	"Adresse enthält Leerraum, Anführungszeichen, Backslash oder Steuerzeichen": "address contains whitespace, quotes, backslash or control characters",
	"Adresse ohne Rechner": "address has no host",
}

// checkMediaURL: mediaurl.Check mit englischer Fassung für die Oberfläche.
func checkMediaURL(u string) error {
	err := mediaurl.Check(u)
	if err == nil {
		return nil
	}
	return uiText(mediaURLEn[err.Error()], err.Error())
}
