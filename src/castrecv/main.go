// castrecv: minimaler Google-Cast-Empfänger (CASTV2) für den Harman Kardon Invoke.
// Meldet sich per mDNS als Chromecast Audio und spielt Medien-URLs über GStreamer/ALSA ab.
// Läuft mit Sendern, die das Gerät nicht per Google-Zertifikat prüfen (Music Assistant,
// Home Assistant, VLC, pychromecast). Der Empfänger ist nachgebildet, keine Google-Software.
package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"math/big"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	nsConnection = "urn:x-cast:com.google.cast.tp.connection"
	nsHeartbeat  = "urn:x-cast:com.google.cast.tp.heartbeat"
	nsDeviceAuth = "urn:x-cast:com.google.cast.tp.deviceauth"
	nsReceiver   = "urn:x-cast:com.google.cast.receiver"
	nsMedia      = "urn:x-cast:com.google.cast.media"
	transportID  = "web-1"
)

var (
	name    = flag.String("name", "HK Invoke", "Anzeigename")
	sink    = flag.String("device", "afterparty_music", "ALSA-Gerät")
	iface   = flag.String("iface", "wlan0", "Netzwerkschnittstelle für mDNS (leer = alle)")
	port    = flag.Int("port", 8009, "Cast-Port (TLS)")
	pUID    = flag.Int("player-uid", 0, "gst-launch als dieser Benutzer (0 = root)")
	pHome   = flag.String("player-home", "", "HOME dieses Benutzers")
	devID   string
	pl      *player
	srv     = &server{conns: map[*conn]bool{}}
	app     map[string]any // gestartete Anwendung oder nil
	appLock sync.Mutex
)

type conn struct {
	c         net.Conn
	ip        string
	since     time.Time  // Annahme (server.mu)
	wmu       sync.Mutex // one message at a time; apart from mu, which admit needs for every new connection
	mu        sync.Mutex
	sender    string          // sourceId des Senders
	joined    map[string]bool // Ziele, mit denen der Sender per CONNECT verbunden ist
	connected bool            // ein CONNECT kam (c.mu)
}

type server struct {
	mu    sync.Mutex
	conns map[*conn]bool
}

func (c *conn) send(src, dst, ns string, payload any) {
	b, _ := json.Marshal(payload)
	c.wmu.Lock()
	defer c.wmu.Unlock()
	c.c.SetWriteDeadline(time.Now().Add(writeWait))
	if err := writeFrame(c.c, &castMessage{Source: src, Dest: dst, Namespace: ns, Payload: b}); err != nil {
		c.drop()
	}
}

// join: a sender joins two at most (the receiver and its app); more, or endless names, would only fill the memory. mu held.
func (c *conn) join(dest string) {
	if len(dest) <= 64 && (len(c.joined) < 8 || c.joined[dest]) {
		c.joined[dest], c.connected = true, true
	}
}

// drop closes the connection at once. tls.Conn.Close would first try to say goodbye, up to 5 s to a client that no
// longer reads.
func (c *conn) drop() {
	if t, ok := c.c.(*tls.Conn); ok {
		t.NetConn().Close()
		return
	}
	c.c.Close()
}

// broadcast schickt an alle Sender, die mit dst verbunden sind.
func (s *server) broadcast(src, ns string, payload any) {
	s.mu.Lock()
	var list []*conn
	for c := range s.conns {
		c.mu.Lock()
		ok := c.joined[src]
		to := c.sender
		c.mu.Unlock()
		if ok {
			list = append(list, c)
			_ = to
		}
	}
	s.mu.Unlock()
	for _, c := range list {
		c.mu.Lock()
		to := c.sender
		c.mu.Unlock()
		c.send(src, to, ns, payload)
	}
}

// getVolume liefert die Lautstärke 0..1 und Stumm, wie afterpartyd sie über den lokalen Bus meldet.
// Ohne Bus ist der Wert unbekannt: volle Lautstärke, nicht stumm.
func getVolume() (float64, bool) {
	if v, m, ok := bus.get(); ok {
		return float64(v) / 100, m
	}
	return 1, false
}

// setVolume reicht die Lautstärke an afterpartyd weiter. Ohne Bus stellt der Empfänger nichts selbst.
func setVolume(vol map[string]any) {
	if !bus.connected() {
		log.Printf("Volume: %v", errNoBus)
		return
	}
	if l, ok := vol["level"].(float64); ok {
		bus.setVolume(int(l*100 + 0.5))
	}
	if m, ok := vol["muted"].(bool); ok {
		bus.setMute(m)
	}
}

func receiverStatus(reqID float64) map[string]any {
	level, m := getVolume()
	st := map[string]any{
		"isActiveInput": true,
		"volume":        map[string]any{"controlType": "attenuation", "level": level, "muted": m, "stepInterval": 0.05},
	}
	appLock.Lock()
	if app != nil {
		st["applications"] = []any{app}
	}
	appLock.Unlock()
	return map[string]any{"type": "RECEIVER_STATUS", "requestId": reqID, "status": st}
}

func mediaStatus(reqID float64) map[string]any {
	level, m := getVolume()
	var list []any
	if s := pl.status(level, m); s != nil {
		list = []any{s}
	}
	if list == nil {
		list = []any{}
	}
	return map[string]any{"type": "MEDIA_STATUS", "requestId": reqID, "status": list}
}

func broadcastMedia() {
	srv.broadcast(transportID, nsMedia, mediaStatus(0))
	bus.reportState()
}
func broadcastReceiver() { srv.broadcast("receiver-0", nsReceiver, receiverStatus(0)) }

func launch(appID string) {
	appLock.Lock()
	app = map[string]any{
		"appId":             appID,
		"universalAppId":    appID,
		"displayName":       "Invoke",
		"isIdleScreen":      false,
		"launchedFromCloud": false,
		"namespaces":        []any{map[string]any{"name": nsMedia}, map[string]any{"name": nsConnection}},
		"sessionId":         "b7a5c1f0-0000-4000-8000-" + devID[len(devID)-12:],
		"statusText":        "Ready To Cast",
		"transportId":       transportID,
	}
	appLock.Unlock()
}

func (c *conn) handle(m *castMessage) {
	if m.Binary {
		return // deviceauth u. Ä.: bewusst nicht beantwortet
	}
	var req map[string]any
	json.Unmarshal(m.Payload, &req)
	typ, _ := req["type"].(string)
	reqID, _ := req["requestId"].(float64)
	reply := func(ns string, p any) { c.send(m.Dest, m.Source, ns, p) }

	switch m.Namespace {
	case nsConnection:
		c.mu.Lock()
		c.sender = m.Source
		if typ == "CONNECT" {
			c.join(m.Dest)
		} else if typ == "CLOSE" {
			delete(c.joined, m.Dest)
		}
		c.mu.Unlock()
	case nsHeartbeat:
		if typ == "PING" {
			reply(nsHeartbeat, map[string]any{"type": "PONG"})
		}
	case nsReceiver:
		switch typ {
		case "GET_STATUS":
			reply(nsReceiver, receiverStatus(reqID))
		case "GET_APP_AVAILABILITY":
			av := map[string]any{}
			if ids, ok := req["appId"].([]any); ok {
				for _, id := range ids {
					av[fmt.Sprint(id)] = "APP_AVAILABLE"
				}
			}
			reply(nsReceiver, map[string]any{"responseType": "GET_APP_AVAILABILITY", "requestId": reqID, "availability": av})
		case "LAUNCH":
			id, _ := req["appId"].(string)
			log.Printf("LAUNCH %s", id)
			launch(id)
			reply(nsReceiver, receiverStatus(reqID))
			broadcastReceiver()
		case "STOP":
			pl.stop()
			appLock.Lock()
			app = nil
			appLock.Unlock()
			reply(nsReceiver, receiverStatus(reqID))
			broadcastReceiver()
		case "SET_VOLUME":
			if v, ok := req["volume"].(map[string]any); ok {
				setVolume(v)
			}
			reply(nsReceiver, receiverStatus(reqID))
			broadcastReceiver()
		default:
			log.Printf("receiver: unknown message %.40q (%d bytes)", typ, len(m.Payload))
		}
	case nsMedia:
		switch typ {
		case "GET_STATUS":
			reply(nsMedia, mediaStatus(reqID))
		case "LOAD":
			media, _ := req["media"].(map[string]any)
			url, _ := media["contentId"].(string)
			log.Printf("LOAD %q (%v)", url, media["contentType"])
			if err := pl.load(media, url); err != nil {
				log.Printf("LOAD refused: %v", err)
				reply(nsMedia, map[string]any{"type": "LOAD_FAILED", "requestId": reqID})
				return
			}
			reply(nsMedia, mediaStatus(reqID))
		case "PLAY":
			pl.resume()
			reply(nsMedia, mediaStatus(reqID))
		case "PAUSE":
			pl.pause()
			reply(nsMedia, mediaStatus(reqID))
		case "STOP":
			pl.stop()
			reply(nsMedia, mediaStatus(reqID))
		case "SET_VOLUME":
			if v, ok := req["volume"].(map[string]any); ok {
				setVolume(v)
			}
			reply(nsMedia, mediaStatus(reqID))
			broadcastReceiver()
		case "SEEK":
			log.Print("SEEK ignored")
			reply(nsMedia, mediaStatus(reqID))
		default:
			log.Printf("media: unknown message %.40q (%d bytes)", typ, len(m.Payload))
		}
	default:
		log.Printf("namespace %.80q: message %.40q (%d bytes)", m.Namespace, typ, len(m.Payload)) // not the content: it can hold keys and names
	}
}

// Verbindungen: höchstens maxConnsPerIP je Adresse und maxConns insgesamt. Ist alles belegt, weicht die älteste
// Verbindung ohne CONNECT, nicht die neue; ohne CONNECT gilt auch eine kürzere Frist bis zur nächsten Nachricht.
const (
	maxConns       = 16
	maxConnsPerIP  = 4
	preConnectWait = 10 * time.Second
	writeWait      = 2 * time.Second // a client that does not read its answers is dropped
)

func (s *server) serve(ln net.Listener) {
	for {
		nc, err := ln.Accept()
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil { // etwa keine freien Dateien: kurz warten statt den Dienst zu beenden
			log.Printf("accept: %v", err)
			time.Sleep(100 * time.Millisecond)
			continue
		}
		c, victim := s.admit(nc)
		if victim != nil {
			victim.drop()
		}
		if c == nil {
			nc.Close()
			continue
		}
		go s.readLoop(c)
	}
}

// admit nimmt nc auf, wenn die Adresse noch Platz hat; bei voller Gesamtzahl weicht die älteste Verbindung ohne
// CONNECT (victim, schon entfernt). c == nil: abgewiesen.
func (s *server) admit(nc net.Conn) (c, victim *conn) {
	ip, _, _ := net.SplitHostPort(nc.RemoteAddr().String())
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for o := range s.conns {
		if o.ip == ip {
			n++
		}
		o.mu.Lock()
		free := !o.connected
		o.mu.Unlock()
		if free && (victim == nil || o.since.Before(victim.since)) {
			victim = o
		}
	}
	if n >= maxConnsPerIP {
		return nil, nil
	}
	if len(s.conns) < maxConns {
		victim = nil
	} else if victim == nil {
		return nil, nil
	} else {
		delete(s.conns, victim)
	}
	c = &conn{c: nc, ip: ip, since: time.Now(), joined: map[string]bool{}}
	s.conns[c] = true
	return c, victim
}

func (s *server) readLoop(c *conn) {
	defer func() {
		c.c.Close()
		s.mu.Lock()
		delete(s.conns, c)
		s.mu.Unlock()
	}()
	for {
		c.mu.Lock()
		wait := preConnectWait
		if c.connected {
			wait = 30 * time.Second // Sender pingt alle 5 s
		}
		c.mu.Unlock()
		c.c.SetReadDeadline(time.Now().Add(wait))
		m, err := readFrame(c.c)
		if err != nil {
			return
		}
		c.handle(m)
	}
}

func selfSigned() tls.Certificate {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		log.Fatalf("Certificate: %v", err)
	}
	tpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		Subject:      pkix.Name{CommonName: "Invoke"},
		NotBefore:    time.Now().Add(-24 * time.Hour),
		NotAfter:     time.Now().Add(10 * 365 * 24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		log.Fatalf("Certificate: %v", err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

func deviceID() string {
	if b, err := os.ReadFile("/sys/class/net/" + *iface + "/address"); err == nil {
		h := strings.ReplaceAll(strings.TrimSpace(string(b)), ":", "")
		return h + "00000000000000000000"[:32-len(h)]
	}
	return "00000000000000000000000000000001"
}

func main() {
	flag.Parse()
	// The player can never gain rights through one of the stock software's setuid programs.
	if _, _, e := syscall.AllThreadsSyscall(syscall.SYS_PRCTL, 38 /* PR_SET_NO_NEW_PRIVS */, 1, 0); e != 0 {
		log.Printf("no_new_privs: %v", e)
	}
	devID = deviceID()
	pl = newPlayer(*sink, broadcastMedia)
	pl.uid, pl.home = *pUID, *pHome
	bus.start()

	// HTTP 8008 und HTTPS 8443: manche Sender fragen /setup/eureka_info ab
	info := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/setup/eureka_info" {
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]any{"name": *name, "version": 12, "build_version": "12", "cast_build_revision": "1.0",
				"ssdp_udn": devID, "hotspot_bssid": "", "uptime": 1, "has_update": false, "wpa_configured": true})
			return
		}
		http.NotFound(w, r)
	})
	cert := selfSigned()
	// Fristen: eine Verbindung, die nichts oder nur langsam sendet, hält keinen Speicher fest
	limits := func(addr string) *http.Server {
		return &http.Server{Addr: addr, Handler: info, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second,
			WriteTimeout: 10 * time.Second, IdleTimeout: 15 * time.Second, MaxHeaderBytes: 16 << 10}
	}
	go func() { log.Printf("Port 8008: %v", limits(":8008").ListenAndServe()) }()
	tlsSrv := limits(":8443")
	tlsSrv.TLSConfig = &tls.Config{Certificates: []tls.Certificate{cert}}
	go func() { log.Printf("Port 8443: %v", tlsSrv.ListenAndServeTLS("", "")) }()

	ln, err := tls.Listen("tcp", fmt.Sprintf(":%d", *port), &tls.Config{Certificates: []tls.Certificate{cert}})
	if err != nil {
		log.Fatal(err)
	}

	go announceCast(*iface, *name, devID, *port)
	log.Printf("castrecv %q id=%s port=%d", *name, devID, *port)
	srv.serve(ln)
}
