package main

import (
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"strings"
	"time"
)

//go:embed web
var webFS embed.FS

// wrapAuth schützt die Oberfläche mit Anmeldeseite und Sitzung.
var wrapAuth = func(w *webServer, h http.Handler) http.Handler { return w.auth(h) }

type webServer struct {
	app    *app
	login  *loginState
	tokens *tokenStore
	https  *httpsMgr // nil: nur HTTP
}

func randomPassword() string {
	b := make([]byte, 8)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func writeJSON(rw http.ResponseWriter, v any) {
	rw.Header().Set("Content-Type", "application/json; charset=utf-8")
	rw.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(rw).Encode(v)
}

func fail(rw http.ResponseWriter, code int, err error) {
	rw.Header().Set("Content-Type", "application/json; charset=utf-8")
	rw.WriteHeader(code)
	json.NewEncoder(rw).Encode(map[string]string{"error": err.Error(), "errorEn": english(err)})
}

func decode(r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(nil, r.Body, 1<<20)
	return json.NewDecoder(r.Body).Decode(v)
}

// ---- Status ----

type statusResp struct {
	Name       string          `json:"name"`
	Version    string          `json:"version"`
	Volume     int             `json:"volume"`
	Muted      bool            `json:"muted"`
	VolKnown   bool            `json:"volumeKnown"`
	WampOK     bool            `json:"wamp"` // Verbindung zur Hersteller-Software (wie device.linkOK)
	Device     deviceStatus    `json:"device"`
	Output     outputStatus    `json:"output"` // gewählte Ausgabe der Tonkette
	Player     map[string]any  `json:"player"`
	Alarm      alarmState      `json:"alarm"`
	NextAlarm  string          `json:"nextAlarm"`
	NextName   string          `json:"nextAlarmName"`
	Timers     []timerView     `json:"timers"`
	Wifi       wifiStatus      `json:"wifi"`
	Sys        sysStatus       `json:"sys"`
	Bluetooth  btState         `json:"bluetooth"`
	BTMode     string          `json:"btMode"`
	Buttons    []buttonEvent   `json:"buttons"`
	Now        string          `json:"now"`
	Timezone   string          `json:"timezone"`
	WebDefault bool            `json:"webDefaultPassword"`
	Demo       bool            `json:"demo"`
	Viz        map[string]bool `json:"viz"` // Leuchtring-Visualizer: Tonabgriff gefunden, zeigt gerade an
	Sources    []sourceInfo    `json:"sources"`
	Active     string          `json:"activeSource"`
	SleepSecs  int             `json:"sleepSecs"`
	Clock      clockStatus     `json:"clock"`
	Update     updateInfo      `json:"update"`
	Voice      voiceStatus     `json:"voice"`
	ESPHome    esphomeStatus   `json:"esphome"`
	Briefing   bool            `json:"briefing"` // Briefing läuft
	HTTPS      httpsStatus     `json:"https"`
	Erase      eraseResult     `json:"erase"` // Ergebnis des letzten Löschens, bis es zur Kenntnis genommen ist
}

type timerView struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Remaining int    `json:"remaining"`
	Total     int    `json:"total"`
}

// orZero: Wert der Abfrage f, ohne Abfrage (Teil noch nicht eingerichtet) der leere Wert = unbekannt
func orZero[T any](f func() T) T {
	if f == nil {
		var z T
		return z
	}
	return f()
}

func (w *webServer) status() statusResp {
	a := w.app
	vol, muted, known := a.vol.Get()
	kind, name, state, title := a.pl.Info()
	set := a.st.Snapshot()
	s := statusResp{
		Name: a.cfg.Get("DEVICE_NAME", hw.DefaultName), Version: a.version, Volume: vol, Muted: muted, VolKnown: known,
		WampOK: hw.linkOK == nil || hw.linkOK(a), Device: deviceStatus{ID: hw.ID, Model: hw.Model, Capabilities: hw.capabilities(), Link: hw.Link, LinkOK: hw.linkOK == nil || hw.linkOK(a)}, Player: map[string]any{"kind": kind, "name": name, "state": state, "title": title},
		Alarm: a.sch.State(), Wifi: orZero(a.wifiFn), Sys: orZero(a.sysFn), Bluetooth: orZero(a.btFn),
		BTMode: a.cfg.Get("BLUETOOTH_PAIRING", "button"), Buttons: a.Buttons(),
		Now: a.sch.Now().Format(time.RFC3339), Timezone: set.Timezone, Demo: demoMode, WebDefault: generatedPasswordActive(a.cfg),
		Viz:     map[string]bool{"tap": demoMode, "active": false},
		Sources: a.src.List(), Active: a.src.Active(), SleepSecs: a.sch.SleepRemaining(), Clock: orZero(a.clkFn),
		Update: a.updateStatus(), Output: a.out.Status(),
	}
	s.Sys.Services = orZero(a.svcFn)
	s.HTTPS = w.https.Status()
	if r := readEraseResult(dataDir); r.Kind != resultDone {
		s.Erase = r
	}
	if a.voice != nil {
		s.Voice = a.voice.Status()
	} else {
		s.Voice = voiceStatus{State: "off"}
	}
	if a.brief != nil {
		s.Briefing = a.brief.Running()
	}
	if a.esphome != nil {
		s.ESPHome = a.esphome.Status()
	} else if demoMode {
		s.ESPHome = esphomeStatus{On: true, Connected: true, Port: esphomePort, Node: "afterparty-demo"}
	}
	if a.viz != nil {
		s.Viz = a.viz.Status()
	}
	if t, n := a.sch.NextAlarm(); !t.IsZero() {
		s.NextAlarm, s.NextName = t.Format(time.RFC3339), n
	}
	s.Timers = []timerView{} // nie null ausliefern: die Oberfläche geht von Listen aus
	for _, t := range set.Timers {
		rem := int(t.End.Sub(a.clock()).Seconds())
		if rem < 0 {
			rem = 0
		}
		s.Timers = append(s.Timers, timerView{t.ID, t.Name, rem, t.Total})
	}
	return s
}

// ---- Einstellungen ----

type deviceSettings struct {
	Name             string `json:"name"`
	SendspinServer   string `json:"sendspinServer"`
	DHCPHostname     string `json:"dhcpHostname"`
	BluetoothPairing string `json:"bluetoothPairing"`
	AirPlay          string `json:"airplay"`                 // on | off (nur lesend; geschaltet wird über die Dienstgruppe airplay)
	StartSound       string `json:"startSound,omitempty"`    // chime | original | off | own (startsound.go); leer: keiner
	StartSoundOwn    bool   `json:"startSoundOwn,omitempty"` // eigener Startklang hochgeladen
	WebPassword      string `json:"webPassword,omitempty"`
}

func (w *webServer) device() deviceSettings {
	c := w.app.cfg
	return deviceSettings{
		Name: c.Get("DEVICE_NAME", hw.DefaultName), SendspinServer: c.Get("SENDSPIN_SERVER", ""),
		DHCPHostname: hostName(c), BluetoothPairing: c.Get("BLUETOOTH_PAIRING", "button"),
		AirPlay: c.Get("AIRPLAY", "on"), StartSound: w.app.sounds.StartSound(), StartSoundOwn: w.app.sounds.ownStart(),
	}
}

func (w *webServer) settings() map[string]any {
	set := w.app.st.Redacted() // Passwörter und Schlüssel nie ausliefern
	if set.Radio == nil {
		set.Radio = []Preset{}
	}
	if set.Alarms == nil {
		set.Alarms = []Alarm{}
	}
	if set.Timers == nil {
		set.Timers = []Timer{}
	}
	if set.Buttons == nil {
		set.Buttons = map[string]map[string]string{}
	}
	return map[string]any{
		"settings": set, "device": w.device(), "actions": actionNames,
		"sourceNames": sourceNames, "version": currentVersion(), "podcasts": podcastPresets, "copySections": copySections,
		"services": serviceDefs(), "groups": serviceGroups(w.app.cfg), "buttonNames": hw.ButtonNames,
		"https": readHTTPSSettings(w.app.cfg), "dnsProviders": dnsProviders,
	}
}

// newMux registers every address; routes adds the access check.
func (w *webServer) newMux() *http.ServeMux {
	mux := http.NewServeMux()
	sub, _ := fs.Sub(webFS, "web")
	mux.Handle("/", http.FileServer(http.FS(sub)))
	mux.HandleFunc("/api/status", func(rw http.ResponseWriter, r *http.Request) {
		if keyScope(r) == "read" {
			writeJSON(rw, readView(w.status(), readStatusSpec))
			return
		}
		writeJSON(rw, w.status())
	})
	mux.HandleFunc("/api/settings", func(rw http.ResponseWriter, r *http.Request) {
		if keyScope(r) == "read" {
			writeJSON(rw, readView(w.settings(), readSettingsSpec))
			return
		}
		writeJSON(rw, w.settings())
	})
	mux.HandleFunc("/api/settings/", func(rw http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut {
			http.Error(rw, "PUT required", http.StatusMethodNotAllowed)
			return
		}
		if err := w.putSettings(strings.TrimPrefix(r.URL.Path, "/api/settings/"), r); err != nil {
			fail(rw, 400, err)
			return
		}
		w.app.emit("settings", nil)
		writeJSON(rw, map[string]bool{"ok": true})
	})
	mux.HandleFunc("/metrics", w.metrics)
	for _, add := range []func(*http.ServeMux){
		w.playRoutes, w.actionRoutes, w.soundRoutes, w.measureRoutes, w.briefingRoutes, w.optionRoutes,
		w.peerRoutes, w.accessRoutes, w.deviceRoutes, w.outputRoutes, w.cmdRoutes, w.backupRoutes, w.updateRoutes, w.wakeRoutes,
		w.eraseRoutes,
	} {
		add(mux)
	}
	return mux
}

func (w *webServer) routes() http.Handler {
	return setupNetGuard(wrapAuth(w, w.newMux()))
}

// postRoute registers POST-only handlers that answer {"ok":true} or 400 with the error.
func postRoute(mux *http.ServeMux) func(string, func(*http.Request) error) {
	return func(path string, f func(r *http.Request) error) {
		mux.HandleFunc(path, func(rw http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost {
				http.Error(rw, "POST required", http.StatusMethodNotAllowed)
				return
			}
			if err := f(r); err != nil {
				fail(rw, 400, err)
				return
			}
			writeJSON(rw, map[string]bool{"ok": true})
		})
	}
}

// getRoute registers handlers that answer a JSON value or 400 with the error.
func getRoute(mux *http.ServeMux) func(string, func(*http.Request) (any, error)) {
	return func(path string, f func(r *http.Request) (any, error)) {
		mux.HandleFunc(path, func(rw http.ResponseWriter, r *http.Request) {
			v, err := f(r)
			if err != nil {
				fail(rw, 400, err)
				return
			}
			writeJSON(rw, v)
		})
	}
}

// playRoutes: Wiedergabe: Lautstärke, Webradio, Wecker.
func (w *webServer) playRoutes(mux *http.ServeMux) {
	a := w.app
	post, getJ := postRoute(mux), getRoute(mux)
	post("/api/volume", func(r *http.Request) error {
		var v struct {
			Volume *int `json:"volume"`
			Delta  *int `json:"delta"`
		}
		if err := decode(r, &v); err != nil {
			return err
		}
		if v.Volume != nil {
			return a.vol.SetVolume(*v.Volume)
		}
		if v.Delta != nil {
			return a.vol.Adjust(*v.Delta)
		}
		return uiErrorf("volume or delta required", "volume oder delta nötig")
	})
	post("/api/mute", func(r *http.Request) error {
		var v struct {
			Muted bool `json:"muted"`
		}
		if err := decode(r, &v); err != nil {
			return err
		}
		return a.vol.SetMute(v.Muted)
	})
	post("/api/radio/play", func(r *http.Request) error {
		var v struct {
			Index int `json:"index"`
		}
		if err := decode(r, &v); err != nil {
			return err
		}
		return a.RadioPlay(v.Index)
	})
	post("/api/radio/url", func(r *http.Request) error { // beliebigen Stream als Webradio (Home Assistant, Sendersuche)
		var v struct{ Name, URL, UUID string }
		if err := decode(r, &v); err != nil {
			return err
		}
		return a.PlayStream(v.Name, v.URL, v.UUID)
	})
	post("/api/radio/stop", func(r *http.Request) error { // stoppt auch ein laufendes Briefing
		if a.brief != nil {
			a.brief.Stop()
		}
		a.pl.Stop()
		return nil
	})
	post("/api/alarm/stop", func(r *http.Request) error { return a.Do("alarm_stop") })
	post("/api/alarm/snooze", func(r *http.Request) error { return a.Do("alarm_snooze") })
	// Sendersuche
	getJ("/api/radio/search", func(r *http.Request) (any, error) {
		return a.rb.Search(r.URL.Query().Get("q"), r.URL.Query().Get("country"))
	})
}

// actionRoutes: Timer, benannte Aktionen, Bluetooth-Kopplung, Dienste neu starten.
func (w *webServer) actionRoutes(mux *http.ServeMux) {
	a := w.app
	post := postRoute(mux)
	post("/api/timers", func(r *http.Request) error {
		var v struct {
			Name    string `json:"name"`
			Seconds int    `json:"seconds"`
		}
		if err := decode(r, &v); err != nil {
			return err
		}
		if v.Seconds < 1 || v.Seconds > 24*3600 {
			return uiErrorf("duration 1 s to 24 h", "Dauer 1 s bis 24 h")
		}
		a.sch.AddTimer(v.Name, v.Seconds)
		return nil
	})
	post("/api/timers/cancel", func(r *http.Request) error {
		var v struct {
			ID string `json:"id"`
		}
		if err := decode(r, &v); err != nil {
			return err
		}
		a.sch.CancelTimer(v.ID)
		return nil
	})
	post("/api/action", func(r *http.Request) error {
		var v struct {
			Action string `json:"action"`
		}
		if err := decode(r, &v); err != nil {
			return err
		}
		return a.Do(v.Action)
	})
	post("/api/bluetooth/pairing", func(r *http.Request) error {
		var v struct {
			Action string `json:"action"`
		}
		if err := decode(r, &v); err != nil {
			return err
		}
		return a.Pair(v.Action)
	})
	post("/api/services/restart", func(r *http.Request) error {
		var v struct {
			Name string `json:"name"`
		}
		if err := decode(r, &v); err != nil {
			return err
		}
		return restartService(v.Name)
	})
}

// optionRoutes: Auswahllisten der Oberfläche (options.go) und Sprachassistent.
func (w *webServer) optionRoutes(mux *http.ServeMux) {
	a := w.app
	post, getJ := postRoute(mux), getRoute(mux)
	getJ("/api/audio/inputs", func(r *http.Request) (any, error) {
		if demoMode { // nie die Soundkarten des Rechners zeigen, auf dem die Demo läuft
			return audioInputs(""), nil
		}
		return audioInputs(asoundDir), nil
	})
	getJ("/api/ha/options", func(r *http.Request) (any, error) { return a.haOptions() })
	getJ("/api/discover", func(r *http.Request) (any, error) { return discover(r.URL.Query().Get("kind")) })
	getJ("/api/audio/level", func(r *http.Request) (any, error) { return a.micLevel(r.URL.Query().Get("dev")) })
	getJ("/api/voice/wake-words", func(r *http.Request) (any, error) { return a.wakeList(), nil })
	getJ("/api/esphome/key", func(r *http.Request) (any, error) { return a.esphomeKeyInfo() })
	mux.HandleFunc("/api/ha/test", func(rw http.ResponseWriter, r *http.Request) {
		var v struct{ URL, Token string }
		if r.Method != http.MethodPost || decode(r, &v) != nil {
			http.Error(rw, `{"error":"POST {url, token}"}`, http.StatusBadRequest)
			return
		}
		writeJSON(rw, a.haTest(v.URL, v.Token))
	})
	post("/api/voice/listen", func(r *http.Request) error {
		if a.voice == nil {
			return uiErrorf("voice assistant not available", "Sprachassistent nicht verfügbar")
		}
		return a.voice.PushToTalk()
	})
	mux.HandleFunc("/api/voice/ha-address", func(rw http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(rw, "POST required", http.StatusMethodNotAllowed)
			return
		}
		ips, err := haAddresses(a.st.Snapshot().HA.URL, lookupHost)
		if err != nil {
			fail(rw, 400, err)
			return
		}
		writeJSON(rw, map[string]string{"addresses": addrList(ips)})
	})
	mux.HandleFunc("/api/voice/wake-test", func(rw http.ResponseWriter, r *http.Request) {
		if err := a.wakeTestRequest(r); err != nil {
			fail(rw, http.StatusBadRequest, err)
			return
		}
		writeJSON(rw, map[string]bool{"ok": true})
	})
	post("/api/voice/mute", func(r *http.Request) error {
		var v struct {
			Muted *bool `json:"muted"`
		}
		if err := decode(r, &v); err != nil || v.Muted == nil {
			return uiErrorf(`"muted": true or false needed`, `"muted": true oder false nötig`)
		}
		if a.voice == nil {
			return uiErrorf("Voice assistant not available", "Sprachassistent nicht verfügbar")
		}
		return a.voice.SetMuted(*v.Muted)
	})
}

// deviceRoutes: Protokolle, WLAN, LED, Ereignisse, Dienstgruppen.
func (w *webServer) deviceRoutes(mux *http.ServeMux) {
	a := w.app
	post := postRoute(mux)
	mux.HandleFunc("/api/logs/stream", func(rw http.ResponseWriter, r *http.Request) {
		if a.logs == nil {
			fail(rw, 503, uiErrorf("logs not available", "Protokolle nicht verfügbar"))
			return
		}
		a.logs.stream(rw, r)
	})
	mux.HandleFunc("/api/logs/names", func(rw http.ResponseWriter, r *http.Request) { writeJSON(rw, logNames()) })
	mux.HandleFunc("/api/logs", func(rw http.ResponseWriter, r *http.Request) {
		t, err := tailLog(r.URL.Query().Get("name"), 200)
		if err != nil {
			fail(rw, 400, err)
			return
		}
		writeJSON(rw, map[string]string{"log": t})
	})
	mux.HandleFunc("/api/wifi/scan", func(rw http.ResponseWriter, r *http.Request) { writeJSON(rw, a.wifi.Scan()) })
	post("/api/wifi/roam", func(r *http.Request) error {
		var v struct {
			BSSID string `json:"bssid"`
		}
		if err := decode(r, &v); err != nil {
			return err
		}
		return a.wifi.RoamTo(v.BSSID)
	})
	mux.HandleFunc("/api/led/test", func(rw http.ResponseWriter, r *http.Request) {
		a.led.Animate("success", false)
		writeJSON(rw, map[string]bool{"ok": true})
	})
	mux.HandleFunc("/api/events", w.events)
	// Ausgabe der Tonkette (output.go)
	post("/api/services/group", func(r *http.Request) error {
		var v struct {
			Group   string `json:"group"`
			Enabled bool   `json:"enabled"`
		}
		if err := decode(r, &v); err != nil {
			return err
		}
		return a.setServiceGroup(v.Group, v.Enabled)
	})
}

// cmdRoutes: Durchsage, Einschlafen, Wecker überspringen, Bluetooth-Steuerung.
func (w *webServer) cmdRoutes(mux *http.ServeMux) {
	a := w.app
	post := postRoute(mux)
	post("/api/announce", func(r *http.Request) error {
		var v announceReq
		if err := decode(r, &v); err != nil {
			return err
		}
		return a.ann.Play(v)
	})
	post("/api/sleep", func(r *http.Request) error {
		var v struct {
			Minutes int `json:"minutes"`
		}
		if err := decode(r, &v); err != nil {
			return err
		}
		a.sch.SetSleep(clamp(v.Minutes, 0, 600))
		return nil
	})
	post("/api/alarms/skip", func(r *http.Request) error {
		var v struct {
			ID   string `json:"id"`
			Skip bool   `json:"skip"`
		}
		if err := decode(r, &v); err != nil {
			return err
		}
		_, err := a.sch.SkipNext(v.ID, v.Skip)
		return err
	})
	post("/api/bluetooth/control", func(r *http.Request) error {
		var v struct {
			Action string `json:"action"`
		}
		if err := decode(r, &v); err != nil {
			return err
		}
		switch v.Action {
		case "play", "pause", "stop", "next", "previous":
			a.bus.Publish("bt-control", map[string]string{"action": v.Action})
			return nil
		}
		return uiErrorf("play, pause, stop, next or previous", "play, pause, stop, next oder previous")
	})
}

// events: Server-Sent Events statt Abfrage alle 2 s. Bei jeder Änderung (Lautstärke, Quelle, Wecker, Einstellungen ...)
// und sonst alle 10 s kommt der vollständige Status; "settings" meldet geänderte Einstellungen. Timer zählt die
// Oberfläche selbst herunter.
func (w *webServer) events(rw http.ResponseWriter, r *http.Request) {
	fl, ok := rw.(http.Flusher)
	if !ok {
		http.Error(rw, "streaming not supported", http.StatusInternalServerError)
		return
	}
	rw.Header().Set("Content-Type", "text/event-stream")
	rw.Header().Set("Cache-Control", "no-store")
	rw.Header().Set("X-Accel-Buffering", "no")
	kick := make(chan string, 8)
	stop := w.app.Listen(func(kind string, _ map[string]any) {
		select {
		case kick <- kind:
		default:
		}
	})
	defer stop()
	send := func(event string, v any) bool {
		b, _ := json.Marshal(v)
		if _, err := fmt.Fprintf(rw, "event: %s\ndata: %s\n\n", event, b); err != nil {
			return false
		}
		fl.Flush()
		return true
	}
	if !send("status", w.status()) {
		return
	}
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case kind := <-kick:
			time.Sleep(150 * time.Millisecond) // Ereignisse bündeln
			settings := kind == "settings"
		drain:
			for {
				select {
				case k := <-kick:
					settings = settings || k == "settings"
				default:
					break drain
				}
			}
			if settings && !send("settings", map[string]bool{"changed": true}) {
				return
			}
			if !send("status", w.status()) {
				return
			}
		case <-t.C:
			if !send("status", w.status()) {
				return
			}
		}
	}
}

// Run startet die Weboberfläche; mit WEB_TLS="on" oder "acme" zusätzlich HTTPS (HTTP leitet dann um).
func (w *webServer) Run(addr string) {
	h := w.routes()
	conns := newConnTracker(webConnsPerIP, webConnsMax, preAuthIdle) // alle Ports zusammen
	if w.https != nil {
		port := w.app.cfg.Get("WEB_TLS_PORT", "443")
		w.login.secure = true
		w.https.Start(context.Background())
		go func() {
			// HTTP-Port: TLS dort direkt, sonst Umleitung auf HTTPS an demselben Port (tls_sniff.go)
			ln, err := net.Listen("tcp", addr)
			if err != nil {
				log.Print(err)
				return
			}
			logf("HTTP on %s: HTTPS on the same port, plain HTTP redirects to it", addr)
			log.Print(serveSniffed(conns.listen(ln), h, w.https.TLSConfig(), []string{hostName(w.app.cfg), "localhost"}, sniffTimeout))
		}()
		srv := newWebHTTPServer(h, conns)
		srv.TLSConfig, srv.ErrorLog = w.https.TLSConfig(), tlsErrorLog()
		ln, err := net.Listen("tcp", ":"+port)
		if err != nil {
			log.Fatal(err)
		}
		logf("Web interface on :%s (HTTPS, %s)", port, map[string]string{"on": "self-signed certificate", "acme": "Let's Encrypt"}[w.https.mode])
		log.Fatal(srv.ServeTLS(conns.listen(ln), "", ""))
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatal(err)
	}
	logf("Web interface on %s", addr)
	log.Fatal(newWebHTTPServer(h, conns).Serve(conns.listen(ln)))
}
