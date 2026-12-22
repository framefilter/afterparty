package main

import (
	"io"
	"net"
	"net/http"
	"os/exec"
	"time"

	"afterparty/mediaurl"
)

// Wiedergabe über stdin (PlayFetched): afterpartyd lädt die geprüfte Adresse selbst und reicht nur den Inhalt an
// gst-launch weiter ("fdsrc ! decodebin"). Die Adresse steht so in keiner Pipeline-Beschreibung und in keiner Shell.
// Jede Weiterleitung wird erneut geprüft (höchstens 5).

var mediaClient = &http.Client{
	Transport: &http.Transport{
		Proxy:                 nil,
		DialContext:           (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 20 * time.Second,
	},
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return uiErrorf("too many redirects", "zu viele Weiterleitungen")
		}
		return mediaurl.Check(req.URL.String())
	},
}

// openMedia lädt eine Adresse (nur http/https, wie mediaurl.Check sie zulässt).
func openMedia(url string) (io.ReadCloser, error) {
	if err := mediaurl.Check(url); err != nil {
		return nil, err
	}
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Afterparty")
	resp, err := mediaClient.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode/100 != 2 {
		resp.Body.Close()
		return nil, uiErrorf("HTTP %d", "HTTP %d", resp.StatusCode)
	}
	return resp.Body, nil
}

// gstStdin: spielt, was auf stdin kommt (Format erkennt decodebin).
func gstStdin(sink string) *exec.Cmd {
	cmd := exec.Command("gst-launch-1.0", "-e", "-t", "fdsrc", "fd=0", "!", "decodebin", "!", "audioconvert", "!",
		"audioresample", "!", "alsasink", "device="+sink)
	asMedia(cmd)
	return cmd
}

// fetch lädt bei PlayFetched den Inhalt (sonst nil).
func (p *player) fetch(s *playSession, url string) (io.ReadCloser, error) {
	if !s.fetch {
		return nil, nil
	}
	return p.open(url)
}

// gstFor baut den Aufruf: mit Adresse (Webradio, uridecodebin) oder über stdin mit dem geladenen Inhalt.
func (p *player) gstFor(s *playSession, kind, url string) *exec.Cmd {
	if s.fetch {
		return p.gstIn(p.sink(kind))
	}
	return p.gst(url, p.sink(kind))
}

// feed kopiert den Inhalt zu gst-launch; endet, wenn eine Seite schließt.
func feed(in io.WriteCloser, body io.Reader) {
	io.Copy(in, body)
	in.Close()
}

func closeBody(b io.ReadCloser) {
	if b != nil {
		b.Close()
	}
}
