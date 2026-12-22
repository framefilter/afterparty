package main

import (
	"bufio"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Mit HTTPS (WEB_TLS) spricht auch der HTTP-Port (80) HTTPS: Das erste Byte jeder Verbindung entscheidet. 0x16 (Beginn
// eines TLS-ClientHello) bekommt HTTPS mit dem Zertifikat des Geräts auf demselben Port, alles andere eine Umleitung
// auf https://<Host>:<Port>/<Pfad>. So geht die verschlüsselte Oberfläche durch jedes Netz, das Port 80 zum
// Lautsprecher durchlässt. Der HTTPS-Port (443) bleibt daneben.

// sniffTimeout: so lange darf eine neue Verbindung bis zum ersten Byte brauchen (gegen Verbindungen, die nichts senden)
const sniffTimeout = 10 * time.Second

// sniffConn: Verbindung mit dem schon gelesenen ersten Byte
type sniffConn struct {
	net.Conn
	r *bufio.Reader
}

func (c *sniffConn) Read(b []byte) (int, error) { return c.r.Read(b) }

// chanListener: Listener, dem serveSniffed die sortierten Verbindungen übergibt
type chanListener struct {
	addr net.Addr
	ch   chan net.Conn
	done chan struct{}
	once sync.Once
}

func newChanListener(a net.Addr) *chanListener {
	return &chanListener{addr: a, ch: make(chan net.Conn), done: make(chan struct{})}
}

func (l *chanListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.ch:
		return c, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}

func (l *chanListener) Close() error   { l.once.Do(func() { close(l.done) }); return nil }
func (l *chanListener) Addr() net.Addr { return l.addr }

// serveSniffed bedient ln: TLS mit app, sonst die Umleitung. names: eigene Namen (Host-Kopfzeilen, die in die
// Umleitung dürfen); wait: Frist bis zum ersten Byte. Kehrt zurück, wenn ln geschlossen wird.
func serveSniffed(ln net.Listener, app http.Handler, cfg *tls.Config, names []string, wait time.Duration) error {
	plain, secure := newChanListener(ln.Addr()), newChanListener(ln.Addr())
	defer plain.Close()
	defer secure.Close()
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	var conns *connTracker // gezählt, wenn ln von connTracker.listen kommt
	if tl, ok := ln.(*trackedListener); ok {
		conns = tl.t
	}
	go newWebHTTPServer(redirectHTTPS(port, names), conns).Serve(plain)
	srv := newWebHTTPServer(app, conns)
	srv.TLSConfig, srv.ErrorLog = cfg, tlsErrorLog()
	go srv.Serve(tls.NewListener(secure, cfg))
	for {
		c, err := ln.Accept()
		if errors.Is(err, net.ErrClosed) {
			return err
		}
		if err != nil {
			time.Sleep(50 * time.Millisecond)
			continue
		}
		go sniff(c, plain, secure, wait)
	}
}

func sniff(c net.Conn, plain, secure *chanListener, wait time.Duration) {
	c.SetReadDeadline(time.Now().Add(wait))
	br := bufio.NewReader(c)
	b, err := br.Peek(1)
	if err != nil {
		c.Close()
		return
	}
	c.SetReadDeadline(time.Time{})
	to := plain
	if b[0] == 0x16 {
		to = secure
	}
	select {
	case to.ch <- &sniffConn{Conn: c, r: br}:
	case <-to.done:
		c.Close()
	}
}

// redirectHTTPS leitet HTTP-Anfragen auf denselben Pfad über HTTPS (Port port) um. Der Host der Anfrage bleibt nur,
// wenn er ein eigener Name (names, auch .lan/.local) oder die angesprochene Adresse ist; sonst die angesprochene
// Adresse (keine Umleitung auf fremde Server über die Host-Kopfzeile).
func redirectHTTPS(port string, names []string) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		local := ""
		if a, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr); ok {
			local, _, _ = net.SplitHostPort(a.String())
		}
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		if !ownHost(host, local, names) {
			host = local
		}
		if port != "443" {
			host = net.JoinHostPort(host, port)
		} else if strings.Contains(host, ":") {
			host = "[" + host + "]"
		}
		target := "https://" + host + r.URL.RequestURI()
		if host == "" || strings.ContainsAny(target, "\r\n") {
			http.Error(rw, "bad request", http.StatusBadRequest)
			return
		}
		http.Redirect(rw, r, target, http.StatusFound) // vorläufig: Browser merken sich 301 dauerhaft, Port und HTTPS-Art können sich ändern
	})
}

func ownHost(host, local string, names []string) bool {
	if host != "" && host == local {
		return true
	}
	h := strings.ToLower(host)
	for _, n := range names {
		n = strings.ToLower(n)
		if n != "" && (h == n || h == n+".lan" || h == n+".local") {
			return true
		}
	}
	return false
}
