package main

import (
	"context"
	"math"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// The ring twinkles warm white while the speaker waits for its Wi-Fi details over Bluetooth. "afterpartyd -ble-setup" is a
// process of its own and reports to afterpartyd over the local bus (bus.go).

// setupButton: Tasten, die etwas freigeben (erstes Web-Passwort). Alle außer dem Drehrad (dreht sich leicht versehentlich) und der Reset-Taste.
func setupButton(name string) bool {
	return name != "" && !strings.HasPrefix(name, "volume") && !strings.HasPrefix(name, "reset")
}

func busClient(sock string) *http.Client {
	return &http.Client{Transport: &http.Transport{DisableKeepAlives: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", sock)
		}}}
}

// showSetup tells afterpartyd every second that the setup is running.
func showSetup(ctx context.Context, sock string) {
	c := busClient(sock)
	c.Timeout = time.Second
	for ctx.Err() == nil {
		if r, err := c.Post("http://bus/setup", "application/json", strings.NewReader("{}")); err == nil {
			r.Body.Close()
		}
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
}

// ---- in afterpartyd ----

// setupShow: when the setup last reported.
type setupShow struct {
	mu sync.Mutex
	at time.Time
}

// report: POST /setup on the bus.
func (s *setupShow) report(*http.Request) error {
	s.mu.Lock()
	s.at = time.Now()
	s.mu.Unlock()
	return nil
}

func (s *setupShow) running(now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.at.IsZero() && now.Sub(s.at) < 4*time.Second
}

// setupScene: Einrichtung über Bluetooth läuft, oder die Weboberfläche wartet auf ihre erste Freigabe: warmweißes Funkeln (Farbe und Helligkeit wie beim Voice PE).
func (a *app) setupScene(now time.Time, fr *ringFrame) bool {
	if !a.setup.running(now) && (a.page == nil || !a.page.needsPress()) && !a.first.waiting(time.Now()) {
		return false
	}
	t := float64(now.UnixMilli()%60000) / 1000
	for i := range fr {
		k := 0.66 * (0.25 + 0.75*math.Pow(0.5+0.5*math.Sin(2*math.Pi*t*(0.5+0.05*float64(i*5%vizLEDs))+float64(i*7)), 3))
		fr[i] = [3]byte{byte(255 * k), byte(227 * k), byte(181 * k)}
	}
	return true
}
