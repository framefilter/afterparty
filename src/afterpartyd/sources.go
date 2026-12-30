package main

import (
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Quellen: wer gerade spielt, mit Titel, für "Läuft gerade", Home Assistant und die Quellen-Regel.
//
// Woher die Zustände kommen:
//   - Spotify (librespot --onevent) und AirPlay (shairport-sync sessioncontrol): `afterpartyd -source-event ...` schickt
//     das Ereignis über /run/afterparty-events.sock (events.go); AirPlay-Titel kommen aus der Metadaten-Pipe (airplay.go).
//   - Bluetooth (btagent, AVRCP) und Cast (castrecv): WAMP-Ereignis "afterparty.source.state".
//   - Webradio: der eigene Player.
//   - UPnP, Sendspin, Tidal, Snapcast melden nichts: sie gelten als spielend, solange ihr Prozess das ALSA-Gerät offen
//     hat (Suche in /proc/*/fd nach /dev/snd/pcm*p, Zuordnung über die Prozess-Eltern zum Dienst).
//
// Quellen-Regel "last" (Standard): Beginnt eine Quelle zu spielen, haben die anderen Pause. Bluetooth und Cast halten
// selbst an ("afterparty.source.claim"), das Webradio stoppt, die übrigen werden über ihren Quellen-Regler stummgeschaltet
// (sie lassen sich von außen nicht anhalten). Endet die neue Quelle, kommen die stummgeschalteten nach 5 s wieder.
// "mix": alle spielen gleichzeitig (altes Verhalten).
//
// Grenzen: höchste Lautstärke gesamt und je Quelle, Startlautstärke je Quelle (Settings.Sources).

type sourceInfo struct {
	Name   string    `json:"name"`
	State  string    `json:"state"` // playing | paused | idle
	Title  string    `json:"title"`
	Artist string    `json:"artist"`
	Album  string    `json:"album"`
	Since  time.Time `json:"since"`
	Muted  bool      `json:"muted"`
}

type SourceLimit struct {
	Max    int `json:"max"`    // höchste Lautstärke in %, 0 = keine Grenze
	Start  int `json:"start"`  // Lautstärke beim Start der Quelle, 0 = unverändert
	TrimDB int `json:"trimDB"` // Pegelausgleich: dauerhaft so viele dB leiser (0 ... 20)
}

// Trims liefert den Pegelausgleich je Quelle (für mixSync.SetTrims).
func (s SourceSettings) Trims() map[string]int {
	t := map[string]int{}
	for n, l := range s.Limits {
		if l.TrimDB > 0 {
			t[n] = l.TrimDB
		}
	}
	return t
}

type SourceSettings struct {
	Policy string                 `json:"policy"` // last | mix
	Max    int                    `json:"max"`    // höchste Lautstärke für alle Quellen, 0 = keine Grenze
	Limits map[string]SourceLimit `json:"limits"`
	DuckDB int                    `json:"duckDB"` // Absenkung der Quellen während einer Durchsage
	// AnnounceVol: Lautstärke der Durchsagen in % des Reglerbereichs, 0 = wie das Gerät
	AnnounceVol int `json:"announceVol,omitempty"`
}

// Quellen, die von außen nicht anhaltbar sind und nur über ihren PCM-Zugriff erkannt werden.
var pcmOnlySources = map[string]bool{"upnp": true, "sendspin": true, "tidal": true, "snapcast": true}

type sourceHub struct {
	a           *app
	mu          sync.Mutex
	s           map[string]*sourceInfo
	claimer     string
	releaseAt   time.Time
	spotifyConn time.Time
	spotifyVol  int             // letzte Lautstärke der Spotify-App in % (-1: unbekannt)
	held        map[string]bool // stumm, weil angehalten (Pause, Schlummertimer): kommt nicht von selbst wieder
	paused      bool            // Sendspin wirklich angehalten: nach dem Ende des Stroms nicht mehr stumm
	airplayVol  int             // letzte Lautstärke des AirPlay-Handys in % (-1: unbekannt)
	airplayMute bool
	unsure      map[string]time.Time // nach einem Neustart: spielt es noch? (confirm)
	saved       []byte               // zuletzt geschriebener Zustand (sources_state.go)
	otherSeen   time.Time            // zuletzt war DLNA, AirPlay oder Cast an
	owner       map[string]int       // PID des Dienstes, seit die Quelle spielt
	procRoot    string
}

func newSourceHub(a *app) *sourceHub {
	h := &sourceHub{a: a, s: map[string]*sourceInfo{}, held: map[string]bool{}, owner: map[string]int{}, spotifyVol: -1, airplayVol: -1, unsure: map[string]time.Time{}, procRoot: "/proc"}
	a.Listen(func(kind string, _ map[string]any) {
		if kind == "settings" { // eine neue Grenze gilt sofort, nicht erst beim nächsten Dreh am Rad
			go h.EnforceMax()
		}
	})
	return h
}

func (h *sourceHub) settings() SourceSettings { return h.a.st.Snapshot().Sources }

// List liefert alle bekannten Quellen (spielende zuerst).
func (h *sourceHub) List() []sourceInfo {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []sourceInfo
	for _, st := range []string{"playing", "paused"} {
		for _, n := range allSourceNames {
			if s := h.s[n]; s != nil && s.State == st {
				c := *s
				c.Muted = h.a.mix != nil && h.a.mix.Muted(n)
				out = append(out, c)
			}
		}
	}
	if out == nil {
		out = []sourceInfo{}
	}
	return out
}

// Active liefert die vorrangige spielende Quelle ("" = keine).
func (h *sourceHub) Active() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.claimer != "" && h.s[h.claimer] != nil && h.s[h.claimer].State == "playing" {
		return h.claimer
	}
	var best string
	var since time.Time
	for n, s := range h.s {
		if s.State == "playing" && (best == "" || s.Since.After(since)) {
			best, since = n, s.Since
		}
	}
	return best
}

// moved: Folgen eines Wechsels von prev nach state.
func (h *sourceHub) moved(name, prev, state string) {
	switch {
	case prev == state:
	case state == "playing":
		h.onStart(name)
	case prev == "playing":
		h.onStop(name, state)
	case state == "idle":
		h.onGone(name)
	}
}

// Update setzt Zustand und (falls angegeben) Titel einer Quelle.
func (h *sourceHub) Update(name, state string, meta map[string]string) {
	if state == "" {
		state = "idle"
	}
	switch state {
	case "playing", "paused", "idle":
	case "buffering", "forward-seek", "reverse-seek":
		state = "playing"
	default:
		state = "idle"
	}
	h.mu.Lock()
	s := h.s[name]
	if s == nil {
		s = &sourceInfo{Name: name, State: "idle"}
		h.s[name] = s
	}
	prev := s.State
	s.State = state
	changed := prev != state
	for k, v := range meta {
		if len(v) > 1000 { // no title is that long
			v = strings.ToValidUTF8(v[:1000], "")
		}
		switch k {
		case "title":
			changed = changed || s.Title != v
			s.Title = v
		case "artist":
			changed = changed || s.Artist != v
			s.Artist = v
		case "album":
			s.Album = v
		}
	}
	if state == "idle" && meta == nil {
		s.Title, s.Artist, s.Album = "", "", ""
	}
	if prev != "playing" && state == "playing" {
		s.Since = h.a.clock()
	}
	h.mu.Unlock()
	h.moved(name, prev, state)
	if changed {
		h.a.emit("source", map[string]any{"name": name, "state": state})
	}
}

func (h *sourceHub) onStart(name string) {
	h.hold(name, false)
	set := h.settings()
	if l, ok := set.Limits[name]; ok && l.Start > 0 {
		go h.a.vol.SetVolume(l.Start)
	}
	if h.a.mix != nil {
		h.a.mix.SetMuted(name, false)
	}
	if set.Policy != "mix" && name != "announce" {
		h.mu.Lock()
		h.claimer, h.releaseAt = name, time.Time{}
		var others []string
		for n, s := range h.s {
			if n != name && s.State == "playing" {
				others = append(others, n)
			}
		}
		h.mu.Unlock()
		h.a.bus.Publish("claim", map[string]string{"source": name}) // Bluetooth und Cast halten selbst an
		for _, o := range others {
			h.yield(o)
		}
	}
	go h.EnforceMax()
}

// yield: Quelle o tritt zurück, weil eine andere begonnen hat.
func (h *sourceHub) yield(o string) {
	switch o {
	case "radio":
		h.a.RadioStop()
	case "bluetooth", "cast", "alarm", "announce":
		// halten selbst an bzw. haben Vorrang
	default:
		if h.a.mix != nil {
			logf("Source %s muted (another source has priority)", o)
			h.a.mix.SetMuted(o, true)
		}
	}
}

func (h *sourceHub) onStop(name, state string) {
	h.mu.Lock()
	// das Ende, das unsere eigene Pause gemacht hat (Handy und Cast bleiben dabei verbunden: "paused")
	ours := (name == "bluetooth" || name == "cast") && state == "paused"
	quiet := name == "sendspin" && h.paused
	// auch angehalten und dann am Telefon beendet; nicht das Ende, das unsere eigene Pause gemacht hat
	if name == h.claimer || h.claimer == "" && h.held[name] && !quiet && !ours {
		h.releaseAt = h.a.clock().Add(5 * time.Second)
	}
	h.paused = h.paused && !quiet
	h.mu.Unlock()
	if quiet && h.a.mix != nil { // der nächste Anfang wird erst nach bis zu 2 s bemerkt: er soll zu hören sein
		h.hold(name, false)
		h.a.mix.SetMuted(name, false)
	}
}

// onGone: eine von uns angehaltene Quelle ist weg (Handy getrennt): was hinter ihr stumm lief, ist wieder zu hören.
func (h *sourceHub) onGone(name string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.claimer == "" && h.held[name] {
		h.held[name] = false
		h.releaseAt = h.a.clock().Add(5 * time.Second)
	}
}

func (h *sourceHub) hold(name string, on bool) {
	h.mu.Lock()
	h.held[name] = on
	h.mu.Unlock()
}

func (h *sourceHub) isHeld(name string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.held[name]
}

// sendspinMeta: Titel vom Sendspin-Player, solange er spielt.
func (h *sourceHub) sendspinMeta(meta map[string]string) {
	h.mu.Lock()
	s := h.s["sendspin"]
	news := s != nil && s.State == "playing" && meta != nil &&
		(s.Title != meta["title"] || s.Artist != meta["artist"] || s.Album != meta["album"])
	h.mu.Unlock()
	if news {
		h.Update("sendspin", "playing", meta)
	}
}

// tick: nach Ende der vorrangigen Quelle die stummgeschalteten Quellen wieder freigeben.
func (h *sourceHub) tick() {
	h.mu.Lock()
	rel := !h.releaseAt.IsZero() && h.a.clock().After(h.releaseAt)
	if rel {
		if c := h.s[h.claimer]; c != nil && c.State == "playing" {
			rel = false
		}
		h.releaseAt = time.Time{}
		if rel {
			h.claimer = ""
		}
	}
	h.mu.Unlock()
	if rel && h.a.mix != nil {
		for _, n := range h.a.mix.MutedList() {
			if h.isHeld(n) {
				continue
			}
			logf("Source %s released", n)
			h.a.mix.SetMuted(n, false)
		}
	}
}

// StopAll hält alles an (Schlummertimer): Webradio stoppt, Bluetooth und Cast pausieren, der Rest wird stumm, bis er
// das nächste Mal zu spielen beginnt.
func (h *sourceHub) StopAll() {
	h.a.RadioStop()
	h.a.bus.Publish("claim", map[string]string{"source": "sleep"})
	h.mu.Lock()
	var playing []string
	for n, s := range h.s {
		if s.State == "playing" {
			playing = append(playing, n)
		}
	}
	h.claimer, h.releaseAt = "", time.Time{}
	h.mu.Unlock()
	for _, n := range playing {
		if n != "radio" && n != "bluetooth" && n != "cast" && slices.Contains(sourceNames, n) && h.a.mix != nil {
			h.hold(n, true)
			h.a.mix.SetMuted(n, true)
		}
		if n == "sendspin" { // sonst liefe Music Assistant stumm weiter und bliebe es am nächsten Morgen
			h.sendspinPause()
		}
	}
}

// Hold hält die spielenden Quellen außer dem Webradio an (Pause und Stopp aus Home Assistant): Bluetooth über das
// Handy (AVRCP), Cast hält selbst an (claim); die anderen haben keinen Steuerweg und werden stumm, bis Release sie
// freigibt oder sie neu zu spielen beginnen (wie beim Schlummertimer). Liefert die angehaltenen.
func (h *sourceHub) Hold() []string {
	h.mu.Lock()
	var held []string
	for n, s := range h.s {
		if s.State == "playing" && n != "radio" && slices.Contains(sourceNames, n) && !h.quiet(n) {
			held = append(held, n)
		}
	}
	h.claimer, h.releaseAt = "", time.Time{}
	h.mu.Unlock()
	for _, n := range held {
		switch n {
		case "bluetooth":
			h.hold(n, true)
			h.a.bus.Publish("bt-control", map[string]string{"action": "pause"})
		case "cast":
			h.hold(n, true)
			h.a.bus.Publish("claim", map[string]string{"source": "pause"})
		default:
			if h.a.mix != nil {
				logf("Source %s muted (paused from Home Assistant)", n)
				h.hold(n, true)
				h.a.mix.SetMuted(n, true)
			}
			if n == "sendspin" {
				h.sendspinPause()
			}
		}
	}
	return held
}

// quiet: schon stumm, weil eine andere Quelle spielt; Play darf sie dann nicht statt dieser fortsetzen.
func (h *sourceHub) quiet(name string) bool { return h.a.mix != nil && h.a.mix.Muted(name) }

// sendspinPause hält Music Assistant wirklich an (die ganze Gruppe, wie dort). Geht das nicht, bleibt es beim Stumm.
func (h *sourceHub) sendspinPause() {
	err := sendspinControl("pause")
	logErr("Sendspin: pause", err)
	h.mu.Lock()
	h.paused = err == nil
	h.mu.Unlock()
}

// Release setzt mit Hold angehaltene Quellen fort (Cast nur vom Handy aus).
func (h *sourceHub) Release(held []string) {
	for _, n := range held {
		switch n {
		case "bluetooth":
			h.hold(n, false)
			h.a.bus.Publish("bt-control", map[string]string{"action": "play"})
		case "cast":
		default:
			h.mu.Lock()
			h.held[n] = false
			if h.claimer == "" { // nach ihrem Ende kommen die anderen wieder
				h.claimer = n
			}
			h.mu.Unlock()
			if h.a.mix != nil {
				h.a.mix.SetMuted(n, false)
			}
			if n == "sendspin" {
				logErr("Sendspin: play", sendspinControl("play"))
			}
		}
	}
}

// maxVolume: höchste Lautstärke für die Quelle name (100: keine Grenze)
func (h *sourceHub) maxVolume(name string) int {
	set := h.settings()
	max := 100
	for _, m := range []int{set.Max, set.Limits[name].Max} {
		if m > 0 && m < max {
			max = m
		}
	}
	return max
}

// tooLoudAtStart: Music Assistant führt Sendspin, AirPlay und DLNA eines Lautsprechers als einen Player. Beginnt es über
// Sendspin, schickt es dorthin zuerst den Pegel, den es von einem der anderen kennt (bei DLNA meist 100). Solange Sendspin
// nicht zu hören ist, gilt darum kein großer Sprung über 25 %.
// Umgekehrt genauso (name: über welches es beginnt).
// young: der Player selbst sagt, dass der Strom neu ist (Stopp und neuer Anfang in unter 2 s sieht der Hub nicht).
// Ohne die anderen gibt es keinen fremden Pegel: dann ist es der Regler des Besitzers, und er gilt.
func (h *sourceHub) tooLoudAtStart(name string, dev, v int, young bool) bool {
	if v <= 25 || v <= dev+20 || !h.otherProtocols() {
		return false
	}
	h.mu.Lock()
	s := h.s[name]
	heard := s != nil && s.State == "playing" && h.a.clock().Sub(s.Since) >= 3*time.Second
	h.mu.Unlock()
	return !heard || young || h.quiet(name)
}

// otherProtocols: ist ein weiterer Dienst an, über den Music Assistant diesen Lautsprecher kennt (ohne Angabe: ja), oder
// war es in den letzten 10 Minuten? Music Assistant merkt erst nach bis zu 90 s, dass DLNA weg ist.
func (h *sourceHub) otherProtocols() bool {
	on := slices.ContainsFunc([]string{"upnp", "airplay", "cast"}, func(g string) bool {
		return groupEnabled(h.a.cfg, serviceDef{Group: g, Default: "on"})
	})
	now := h.a.clock()
	h.mu.Lock()
	defer h.mu.Unlock()
	if on {
		h.otherSeen = now
	}
	return on || !h.otherSeen.IsZero() && now.Sub(h.otherSeen) < 10*time.Minute
}

// EnforceMax senkt die Lautstärke auf die Grenze der spielenden Quelle bzw. die Gesamtgrenze.
func (h *sourceHub) EnforceMax() {
	max := h.maxVolume(h.Active())
	if max >= 100 {
		return
	}
	if v, _, known := h.a.vol.Get(); known && v > max {
		logf("Volume %d %% above the limit, set to %d %%", v, max)
		h.a.vol.SetVolume(max)
	}
}

// ---- Ereignisse der Dienste ----

// spotifyEvent verarbeitet ein librespot-Ereignis (Umgebung von --onevent).
func (h *sourceHub) spotifyEvent(env map[string]string) {
	switch env["PLAYER_EVENT"] {
	case "session_connected":
		h.mu.Lock()
		h.spotifyConn = h.a.clock()
		h.mu.Unlock()
	case "session_disconnected", "stopped":
		h.Update("spotify", "idle", nil)
	case "playing":
		h.Update("spotify", "playing", map[string]string{})
	case "paused":
		h.Update("spotify", "paused", map[string]string{})
	case "track_changed":
		h.mu.Lock()
		st := "idle"
		if s := h.s["spotify"]; s != nil {
			st = s.State
		}
		h.mu.Unlock()
		var artists []string
		for _, x := range strings.Split(env["ARTISTS"], "\n") {
			if x = strings.TrimSpace(x); x != "" {
				artists = append(artists, x)
			}
		}
		h.Update("spotify", st, map[string]string{"title": env["NAME"], "artist": strings.Join(artists, ", "), "album": env["ALBUM"]})
	case "volume_changed":
		h.spotifyVolume(env["VOLUME"])
	}
}

// spotifyVolume: the slider in the app, 0 to 65535
func (h *sourceHub) spotifyVolume(vol string) {
	v, err := strconv.Atoi(vol)
	if err != nil || v < 0 || v > 65535 {
		return
	}
	v = (v*100 + 32767) / 65535
	h.mu.Lock()
	was := h.spotifyVol
	// beim Verbinden meldet die App ihre gespeicherte Lautstärke; nach einem Neustart ist der erste Wert nur der Bezug
	fresh := was < 0 || h.a.clock().Sub(h.spotifyConn) < 3*time.Second
	h.spotifyVol = v
	h.mu.Unlock()
	if dev, _, known := h.a.vol.Get(); !fresh && known {
		h.a.vol.SetVolume(followSlider(dev, was, v))
	}
}

// followSlider: neue Lautstärke des Geräts, wenn der Regler einer App von was auf v geht. Die App kennt die des Geräts
// nicht: steht sie auf 100 und das Gerät auf 20, wäre ein Schritt nach unten sonst ein Sprung auf 94. Nach unten und nach
// oben anteilig, nach oben höchstens doppelt so weit wie der Regler; ganz unten ist 0, und stehen beide gleich, bleiben sie es.
func followSlider(dev, was, v int) int {
	was, v = min(max(was, 0), 100), min(max(v, 0), 100) // the player reports them, and it may have been taken over
	switch {
	case v < was:
		return dev * v / was
	case v > was:
		return dev + min(((100-dev)*(v-was)+(99-was)/2)/(100-was), 2*(v-was))
	}
	return dev
}

// airplayEvent verarbeitet shairport-sync-Ereignisse: "playing", "idle", "volume <dB>[,...]".
func (h *sourceHub) airplayEvent(args []string) {
	if len(args) == 0 {
		return
	}
	switch args[0] {
	case "playing":
		h.Update("airplay", "playing", map[string]string{})
	case "idle":
		h.Update("airplay", "idle", nil)
		h.mu.Lock()
		h.airplayVol = -1 // die nächste Sitzung beginnt mit der gespeicherten Lautstärke des Handys: nur der Bezug
		h.mu.Unlock()
	case "volume":
		if len(args) < 2 {
			return
		}
		db, err := strconv.ParseFloat(strings.Split(args[1], ",")[0], 64)
		if err != nil || math.IsNaN(db) {
			return
		}
		h.airplaySlider(db)
	}
}

// airplaySlider: der Regler des Handys kennt den Pegel des Geräts nicht und wird ihm auch nicht nachgeführt; er gilt wie
// der von Spotify schrittweise (followSlider). -144 dB ist Stumm, kein Pegel.
func (h *sourceHub) airplaySlider(db float64) {
	h.mu.Lock()
	was, muted := h.airplayVol, h.airplayMute
	h.airplayMute = db <= -144
	if !h.airplayMute {
		h.airplayVol = airplayPercent(db)
	}
	v, mute := h.airplayVol, h.airplayMute
	h.mu.Unlock()
	if mute != muted {
		logErr("AirPlay: mute", h.a.vol.SetMute(mute))
	}
	if dev, _, known := h.a.vol.Get(); known && !mute && was >= 0 && was != v {
		h.a.vol.SetVolume(followSlider(dev, was, v))
	}
}

// airplayPercent: AirPlay-Lautstärke (-30 ... 0 dB, -144 = stumm) in % (linear in dB wie der Regler am iPhone).
func airplayPercent(db float64) int {
	if db <= -30 {
		return 0
	}
	if db >= 0 {
		return 100
	}
	return int((db+30)/30*100 + 0.5)
}

// ---- Erkennung über das ALSA-Gerät (UPnP, Sendspin, Tidal, Snapcast) ----

// pcmGroups liefert die Dienstgruppen, deren Prozesse gerade ein Wiedergabegerät offen haben.
func (h *sourceHub) pcmGroups() map[string]bool {
	svcPid := map[int]string{} // PID des Dienstskripts -> Gruppe
	for _, d := range serviceDefs() {
		if p := readPid(d.Name); p > 0 {
			svcPid[p] = d.Group
		}
	}
	open := map[string]bool{}
	ents, _ := os.ReadDir(h.procRoot)
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		fds, err := os.ReadDir(filepath.Join(h.procRoot, e.Name(), "fd"))
		if err != nil {
			continue
		}
		has := false
		for _, fd := range fds {
			t, err := os.Readlink(filepath.Join(h.procRoot, e.Name(), "fd", fd.Name()))
			if err == nil && strings.HasPrefix(t, "/dev/snd/pcm") && strings.HasSuffix(t, "p") {
				has = true
				break
			}
		}
		if !has {
			continue
		}
		// über die Eltern zum Dienstskript (die Dienste enden mit exec: meist ist es der Prozess selbst)
		for p, i := pid, 0; p > 1 && i < 8; i++ {
			if g, ok := svcPid[p]; ok {
				open[g] = true
				break
			}
			p = h.ppid(p)
		}
	}
	return open
}

func (h *sourceHub) ppid(pid int) int {
	b, err := os.ReadFile(filepath.Join(h.procRoot, strconv.Itoa(pid), "stat"))
	if err != nil {
		return 0
	}
	s := string(b)
	i := strings.LastIndexByte(s, ')')
	if i < 0 {
		return 0
	}
	f := strings.Fields(s[i+1:])
	if len(f) < 2 {
		return 0
	}
	p, _ := strconv.Atoi(f[1])
	return p
}

// Run prüft alle 2 s die Geräte-Zugriffe und gibt Quellen nach Ende der vorrangigen frei.
func (h *sourceHub) Run() {
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for range t.C {
		open := h.pcmGroups()
		for g := range pcmOnlySources {
			h.mu.Lock()
			cur := "idle"
			if s := h.s[g]; s != nil {
				cur = s.State
			}
			h.mu.Unlock()
			want := map[bool]string{true: "playing", false: "idle"}[open[g]]
			if cur != want {
				h.Update(g, want, nil)
			}
		}
		if !strings.HasPrefix(h.a.st.Snapshot().Output.ID, "bt:") { // über Bluetooth ist kein Gerät in /dev/snd offen
			h.confirm(open)
		}
		h.dropDead()
		h.tick()
		h.persist()
	}
}

// Quellen, die Anfang und Ende selbst melden, und das Programm, das es tut.
var eventSources = map[string]string{"spotify": "librespot", "airplay": "shairport", "cast": "castrecv"}

// dropDead beendet Quellen, deren Dienst nicht mehr läuft oder neu gestartet ist: das Ende meldet dann niemand, und die
// Quelle spielte sonst für immer und hielte andere stumm.
func (h *sourceHub) dropDead() {
	for n, svc := range eventSources {
		pid := readPid(svc)
		h.mu.Lock()
		on := h.s[n] != nil && h.s[n].State != "idle"
		was, seen := h.owner[n]
		if on {
			h.owner[n] = pid
		} else {
			delete(h.owner, n)
		}
		h.mu.Unlock()
		if on && (!pidAlive(pid) || seen && was != pid) {
			h.Update(n, "idle", nil)
			h.mu.Lock()
			delete(h.owner, n)
			h.mu.Unlock()
		}
	}
}

// check prüft die Regel, hält Grenzen ein und lässt Quellen ohne Grenze weg.
func (v *SourceSettings) check() error {
	if v.Policy != "last" && v.Policy != "mix" {
		return uiErrorf("source rule last or mix", "Quellen-Regel last oder mix")
	}
	v.Max = clamp(v.Max, 0, 100)
	v.DuckDB = clamp(v.DuckDB, 0, 40)
	v.AnnounceVol = clamp(v.AnnounceVol, 0, 100)
	lim := map[string]SourceLimit{}
	for n, l := range v.Limits {
		l.Max, l.Start, l.TrimDB = clamp(l.Max, 0, 100), clamp(l.Start, 0, 100), clamp(l.TrimDB, 0, 20)
		if l.Max > 0 || l.Start > 0 || l.TrimDB > 0 {
			lim[n] = l
		}
	}
	v.Limits = lim
	return nil
}
