package main

import (
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// improvJoiner gibt die WLAN-Daten an Harmans Einrichtungsseite auf diesem Lautsprecher und wartet auf das WLAN.
// So bleiben die Daten dort, wo auch Harmans eigene Einrichtung sie ablegt. Sie stehen nie im Protokoll.
type improvJoiner struct {
	url        string
	up         func() bool
	wait, poll time.Duration
	logf       func(string, ...any)
	mu         sync.Mutex
	used       bool   // das WLAN, wenn es eines gibt, kam über uns
	said       string // the page's last answer in the log
	ok         atomic.Bool
}

func newImprovJoiner(url string, up func() bool, logf func(string, ...any)) *improvJoiner {
	return &improvJoiner{url: url, up: up, wait: time.Minute, poll: time.Second, logf: logf}
}

func (j *improvJoiner) joined() bool { return j.ok.Load() }

func (j *improvJoiner) join(ssid, pass string) error {
	j.mu.Lock() // derselbe Befehl nach einem Abbruch wartet auf den ersten
	defer j.mu.Unlock()
	if j.up() {
		if j.used {
			j.ok.Store(true)
			return nil
		}
		return errors.New("already on a Wi-Fi, nothing changed")
	}
	if len(pass) < 8 || len(pass) > 64 { // WPA; Netze ohne Passwort nimmt Harmans Seite so nicht an
		return errors.New("a Wi-Fi password has 8 to 64 characters")
	}
	j.used = true
	// eigene Adresse des Lautsprechers, Harmans selbst signiertes Zertifikat
	j.said = ""
	c := &http.Client{Timeout: 20 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	form := url.Values{"SSID": {ssid}, "Security": {"WPA-PSK"}, "Passphrase": {pass}}.Encode()
	end := time.Now().Add(j.wait)
	for sent := false; time.Now().Before(end); time.Sleep(j.poll) {
		if j.up() {
			j.ok.Store(true)
			return nil
		}
		if !sent {
			sent = j.send(c, form)
		}
	}
	return errors.New("no connection to this Wi-Fi within a minute (wrong password?)")
}

// send: "continue" heißt angenommen; bei "reconnect" wechselt der Zugangspunkt erst den Kanal, dann noch einmal.
func (j *improvJoiner) send(c *http.Client, form string) bool {
	r, err := c.Post(j.url, "application/x-www-form-urlencoded", strings.NewReader(form))
	if err != nil {
		j.logf("Setup over Bluetooth: the speaker's setup page does not answer")
		return false
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(r.Body, 4096))
	ok := strings.Contains(string(b), "continue")
	// Only known words and the length: the answer itself could repeat the Wi-Fi name or password
	said := fmt.Sprintf("%d bytes", len(b))
	for _, w := range []string{"continue", "reconnect", "touch", "press", "button", "confirm", "error", "fail"} {
		if strings.Contains(strings.ToLower(string(b)), w) {
			said += " " + w
		}
	}
	if said = fmt.Sprintf("status %d, accepted %v, answer: %s", r.StatusCode, ok, said); said != j.said {
		j.said = said
		j.logf("Setup over Bluetooth: Wi-Fi details handed over (%s)", said)
	}
	return ok
}
