package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"math"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Freigabe der Einrichtung über Bluetooth am Gerät, wie beim Home Assistant Voice PE (ESPHome, improv_ble): Erst nach
// einem Tastendruck nimmt der Lautsprecher ein WLAN an, eine Minute lang; nach einem gescheiterten Versuch eine weitere.
// Solange die Einrichtung läuft, funkelt der Ring warmweiß. "afterpartyd -ble-setup" ist ein eigener Prozess: Tasten und
// Ring erreicht er über den lokalen Bus von afterpartyd (bus.go).

const improvAuthFor = time.Minute

type improvAuth struct {
	mu    sync.Mutex
	until time.Time
}

func (a *improvAuth) press() { a.mu.Lock(); a.until = time.Now().Add(improvAuthFor); a.mu.Unlock() }

func (a *improvAuth) ok() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return time.Now().Before(a.until)
}

func (a *improvAuth) state() byte {
	if a.ok() {
		return improvAuthorized
	}
	return improvAwaiting
}

// setupButton: Tasten, die freigeben. Alle außer dem Drehrad (dreht sich leicht versehentlich) und der Reset-Taste.
func setupButton(name string) bool {
	return name != "" && !strings.HasPrefix(name, "volume") && !strings.HasPrefix(name, "reset")
}

func busClient(sock string) *http.Client {
	return &http.Client{Transport: &http.Transport{DisableKeepAlives: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", sock)
		}}}
}

// listenButtons gibt bei jedem passenden Tastendruck frei, bis ctx endet; startet afterpartyd neu, verbindet es sich wieder.
func (a *improvAuth) listenButtons(ctx context.Context, sock string, retry time.Duration) {
	for ctx.Err() == nil {
		a.readButtons(ctx, sock)
		select {
		case <-ctx.Done():
		case <-time.After(retry):
		}
	}
}

func (a *improvAuth) readButtons(ctx context.Context, sock string) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://bus/events", nil)
	if err != nil {
		return
	}
	r, err := busClient(sock).Do(req)
	if err != nil {
		return
	}
	defer r.Body.Close()
	event := ""
	for sc := bufio.NewScanner(r.Body); sc.Scan(); {
		if e, ok := strings.CutPrefix(sc.Text(), "event: "); ok {
			event = e
		}
		d, ok := strings.CutPrefix(sc.Text(), "data: ")
		var v struct{ Name string }
		if ok && event == "button" && json.Unmarshal([]byte(d), &v) == nil && setupButton(v.Name) {
			a.press()
		}
	}
}

// showSetup meldet afterpartyd jede Sekunde, dass die Einrichtung läuft, und ob sie auf einen Tastendruck wartet.
func showSetup(ctx context.Context, sock string, waiting func() bool) {
	c := busClient(sock)
	c.Timeout = time.Second
	for ctx.Err() == nil {
		b, _ := json.Marshal(map[string]bool{"waiting": waiting()})
		if r, err := c.Post("http://bus/setup", "application/json", bytes.NewReader(b)); err == nil {
			r.Body.Close()
		}
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
}

// ---- in afterpartyd ----

// setupShow: was die Einrichtung zuletzt gemeldet hat.
type setupShow struct {
	mu      sync.Mutex
	at      time.Time
	waiting bool
}

func (s *setupShow) set(waiting bool) {
	s.mu.Lock()
	s.at, s.waiting = time.Now(), waiting
	s.mu.Unlock()
}

// report: POST /setup auf dem Bus.
func (s *setupShow) report(r *http.Request) error {
	var v struct{ Waiting bool }
	if err := decode(r, &v); err != nil {
		return err
	}
	s.set(v.Waiting)
	return nil
}

func (s *setupShow) get(now time.Time) (running, waiting bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	running = !s.at.IsZero() && now.Sub(s.at) < 4*time.Second
	return running, running && s.waiting
}

// setupTakes: der Druck gibt gerade die Einrichtung frei und soll nichts anderes auslösen (etwa stumm schalten).
func (a *app) setupTakes(name string) bool {
	running, waiting := a.setup.get(time.Now())
	takes := waiting && setupButton(name)
	if running {
		logf("Setup over Bluetooth: button %s (waiting for one: %v, allows it: %v)", name, waiting, takes)
	}
	return takes
}

// setupScene: Einrichtung über Bluetooth läuft, oder die Weboberfläche wartet auf ihre erste Freigabe: warmweißes Funkeln (Farbe und Helligkeit wie beim Voice PE).
func (a *app) setupScene(now time.Time, fr *ringFrame) bool {
	if running, _ := a.setup.get(now); !running && (a.page == nil || !a.page.needsPress()) && !a.first.waiting(time.Now()) {
		return false
	}
	t := float64(now.UnixMilli()%60000) / 1000
	for i := range fr {
		k := 0.66 * (0.25 + 0.75*math.Pow(0.5+0.5*math.Sin(2*math.Pi*t*(0.5+0.05*float64(i*5%vizLEDs))+float64(i*7)), 3))
		fr[i] = [3]byte{byte(255 * k), byte(227 * k), byte(181 * k)}
	}
	return true
}
