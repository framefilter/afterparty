package main

import (
	"bufio"
	"encoding/json"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"time"
)

// Ereignisse der Dienste an afterpartyd: librespot (--onevent), shairport-sync (sessioncontrol) und die Sperre von
// Harmans Zurücksetzen (Quelle "button") rufen
// `afterpartyd -source-event <quelle> [argumente]` auf. Dieser kurze Aufruf schickt das Ereignis (Argumente und die
// librespot-Umgebung) als eine JSON-Zeile über den Unix-Socket /run/afterparty-events.sock an das laufende afterpartyd und
// endet sofort; er wartet höchstens 1 s und meldet nie einen Fehler zurück (der Dienst soll nie hängen).

type sourceEvent struct {
	Source string            `json:"source"`
	Args   []string          `json:"args"`
	Env    map[string]string `json:"env"`
}

var eventEnv = []string{"PLAYER_EVENT", "TRACK_ID", "NAME", "ARTISTS", "ALBUM", "VOLUME", "SINK_STATUS", "POSITION_MS", "DURATION_MS"}

// sendSourceEvent ist der Client (Aufruf aus den Diensten).
func sendSourceEvent(src string, args []string) {
	ev := sourceEvent{Source: src, Args: args, Env: map[string]string{}}
	for _, k := range eventEnv {
		if v, ok := os.LookupEnv(k); ok {
			ev.Env[k] = v
		}
	}
	c, err := net.DialTimeout("unix", eventsSock, time.Second)
	if err != nil {
		return
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(time.Second))
	b, _ := json.Marshal(ev)
	c.Write(append(b, '\n'))
}

// serveEvents nimmt Ereignisse an und gibt sie an die Quellen weiter.
func (a *app) serveEvents() {
	os.Remove(eventsSock)
	ln, err := net.Listen("unix", eventsSock)
	if err != nil {
		logf("Event socket: %v", err)
		return
	}
	os.Chmod(eventsSock, 0o666) // players without root report here too; eventAllowed says who may report what
	var lim eventLimit
	for {
		c, err := ln.Accept()
		if err != nil {
			time.Sleep(time.Second)
			continue
		}
		done := lim.enter(a.cfg, c)
		if done == nil {
			c.Close()
			continue
		}
		go func() {
			defer done()
			defer c.Close()
			a.readEvent(c)
		}()
	}
}

func (a *app) readEvent(c net.Conn) {
	c.SetDeadline(time.Now().Add(2 * time.Second))
	line, err := bufio.NewReader(io.LimitReader(c, 64<<10)).ReadString('\n')
	if err != nil && line == "" {
		return
	}
	var ev sourceEvent
	if json.Unmarshal([]byte(strings.TrimSpace(line)), &ev) == nil && eventAllowed(a.cfg, c, ev.Source) {
		a.handleSourceEvent(ev)
	}
}

// eventLimit: at most eventsPerUser reports at a time from one user, so that no player crowds out the others.
type eventLimit struct {
	mu   sync.Mutex
	open map[int]int
}

const eventsPerUser = 16

// enter counts a connection; nil: too many from this user, or nobody who has anything to report. The function returned takes it off again.
func (l *eventLimit) enter(cfg *shellConfig, c net.Conn) func() {
	uc, ok := c.(*net.UnixConn)
	if !ok {
		return nil
	}
	uid, err := peerUID(uc)
	if err != nil {
		return nil
	}
	if uid != 0 && uid != os.Geteuid() && uid != sourceUID(cfg, "spotify") && uid != sourceUID(cfg, "airplay") && uid != sourceUID(cfg, "snapcast") {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.open[uid] >= eventsPerUser {
		return nil
	}
	if l.open == nil {
		l.open = map[int]int{}
	}
	l.open[uid]++
	return func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		if l.open[uid]--; l.open[uid] <= 0 {
			delete(l.open, uid)
		}
	}
}

// eventAllowed: root (and the daemon's own user) reports everything, a player's user only for its own source.
func eventAllowed(cfg *shellConfig, c net.Conn, src string) bool {
	uc, ok := c.(*net.UnixConn)
	if !ok {
		return false
	}
	uid, err := peerUID(uc)
	if err != nil {
		return false
	}
	return uid == 0 || uid == os.Geteuid() || uid == sourceUID(cfg, src)
}

// sourceUID: the user a source's player runs as, 0 = root
func sourceUID(cfg *shellConfig, src string) int {
	key := map[string]string{"spotify": "SPOTIFY_UID", "airplay": "AIRPLAY_UID", "snapcast": "SNAPCAST_UID"}[src]
	if key == "" {
		return 0
	}
	return parseUID(playerUID(cfg, key))
}

func (a *app) handleSourceEvent(ev sourceEvent) {
	switch ev.Source {
	case "spotify":
		a.keepSpotifyLogin(ev.Env["PLAYER_EVENT"])
		a.src.spotifyEvent(ev.Env)
	case "airplay":
		a.src.airplayEvent(ev.Args)
	case "snapcast":
		a.snapVol.event(ev.Args)
	case "button": // kurzer Druck der Reset-Taste über die Sperre von Harmans Zurücksetzen (targets/invoke/target.sh)
		if len(ev.Args) == 2 && ev.Args[0] == "reset" && ev.Args[1] == "short" {
			a.onButton("reset", "short")
		}
	}
}
