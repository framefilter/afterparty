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
