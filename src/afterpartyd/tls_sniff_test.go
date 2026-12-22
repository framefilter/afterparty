package main

import (
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Port 80 mit HTTPS: TLS-Verbindungen (erstes Byte 0x16) bekommen HTTPS mit dem Zertifikat des Geräts auf demselben
// Port, alles andere eine Umleitung auf https://<Host>:<Port>/<Pfad>. Fremde Host-Kopfzeilen werden nicht übernommen,
// wer nichts sendet, wird nach der Frist getrennt.
func TestSniffPortServesBoth(t *testing.T) {
	cert, err := ensureCert(t.TempDir(), "testraum")
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	app := http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) { io.WriteString(rw, "app "+r.URL.Path) })
	cfg := &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
	go serveSniffed(ln, app, cfg, []string{"testraum"}, 300*time.Millisecond)
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	addr := ln.Addr().String()

	pool := x509.NewCertPool()
	leaf, _ := x509.ParseCertificate(cert.Certificate[0])
	pool.AddCert(leaf)
	cl := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	r, err := cl.Get("https://" + addr + "/login.html")
	if err != nil {
		t.Fatalf("HTTPS auf dem HTTP-Port: %v", err)
	}
	b, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if string(b) != "app /login.html" {
		t.Errorf("HTTPS: %q", b)
	}

	redirect := func(host string) string {
		req, _ := http.NewRequest("GET", "http://"+addr+"/login.html?x=1", nil)
		req.Host = host
		r, err := cl.Do(req)
		if err != nil {
			t.Fatalf("HTTP: %v", err)
		}
		r.Body.Close()
		if r.StatusCode != http.StatusFound {
			t.Errorf("HTTP %s: Status %d", host, r.StatusCode)
		}
		return r.Header.Get("Location")
	}
	p := ":" + strconv.Itoa(port)
	for host, want := range map[string]string{
		"127.0.0.1" + p:      "https://127.0.0.1" + p + "/login.html?x=1",
		"testraum":           "https://testraum" + p + "/login.html?x=1",
		"testraum.local" + p: "https://testraum.local" + p + "/login.html?x=1",
		"TESTRAUM.lan":       "https://TESTRAUM.lan" + p + "/login.html?x=1",
		"evil.example" + p:   "https://127.0.0.1" + p + "/login.html?x=1",
		"testraum.evil":      "https://127.0.0.1" + p + "/login.html?x=1",
	} {
		if got := redirect(host); got != want {
			t.Errorf("Host %q: Umleitung %q, erwartet %q", host, got, want)
		}
	}

	checkSilentClosed(t, addr)

	// eine stumme Verbindung hält andere nicht auf
	c2, _ := net.Dial("tcp", addr)
	defer c2.Close()
	if _, err := cl.Get("https://" + addr + "/"); err != nil {
		t.Errorf("neben einer stummen Verbindung: %v", err)
	}
}

// checkSilentClosed: eine Verbindung ohne ein Byte (slowloris) wird nach der Frist geschlossen
func checkSilentClosed(t *testing.T, addr string) {
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	c.SetReadDeadline(time.Now().Add(3 * time.Second))
	start := time.Now()
	_, err = c.Read(make([]byte, 1))
	c.Close()
	if err == nil || strings.Contains(err.Error(), "timeout") || time.Since(start) > 2*time.Second {
		t.Errorf("stumme Verbindung nicht nach der Frist getrennt: %v nach %v", err, time.Since(start))
	}

}
