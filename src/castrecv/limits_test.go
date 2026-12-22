package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"sync"
	"testing"
	"time"
)

// SEC-9: Ein Rahmen über 64 KiB wird abgelehnt, bevor Speicher dafür belegt wird (Cast-Nachrichten sind klein).
func TestReadFrameCap(t *testing.T) {
	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], maxFrame+1)
	if _, err := readFrame(bytes.NewReader(hdr[:])); err == nil {
		t.Fatal("übergroßer Rahmen angenommen")
	}
}

// flakyListener: ein vorübergehender Fehler beim Annehmen, danach echte Verbindungen.
type flakyListener struct {
	net.Listener
	once sync.Once
}

func (f *flakyListener) Accept() (net.Conn, error) {
	var first bool
	f.once.Do(func() { first = true })
	if first {
		return nil, errors.New("too many open files")
	}
	return f.Listener.Accept()
}

func dialFrom(t *testing.T, ip, addr string) net.Conn {
	t.Helper()
	d := net.Dialer{LocalAddr: &net.TCPAddr{IP: net.ParseIP(ip)}}
	c, err := d.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

// serverClosed: der Dienst hat die Verbindung geschlossen (EOF statt Zeitablauf).
func serverClosed(c net.Conn) bool {
	c.SetReadDeadline(time.Now().Add(time.Second))
	_, err := c.Read(make([]byte, 1))
	var ne net.Error
	return err != nil && !(errors.As(err, &ne) && ne.Timeout())
}

func (s *server) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.conns)
}

func waitCount(t *testing.T, s *server, n int) {
	t.Helper()
	for i := 0; i < 100 && s.count() != n; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if s.count() != n {
		t.Fatalf("%d Verbindungen (erwartet %d)", s.count(), n)
	}
}

// SEC-9: Ein Fehler beim Annehmen beendet den Dienst nicht. Eine Adresse, die ihre Grenze hält, sperrt keine andere
// aus; ist alles belegt, weicht die älteste Verbindung ohne CONNECT, nie ein verbundener Sender.
func TestServeSurvivesAndCapsConnections(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &server{conns: map[*conn]bool{}}
	go s.serve(&flakyListener{Listener: ln})
	defer ln.Close()
	addr := ln.Addr().String()
	var first net.Conn
	for i := 0; i < maxConnsPerIP; i++ {
		c := dialFrom(t, "127.0.0.2", addr)
		if first == nil {
			first = c
		}
		waitCount(t, s, i+1)
	}
	if !serverClosed(dialFrom(t, "127.0.0.2", addr)) {
		t.Fatal("Verbindung über der Grenze der Adresse angenommen")
	}
	// weitere Adressen füllen bis maxConns: angenommen, obwohl 127.0.0.2 seine Grenze hält
	for i := maxConnsPerIP; i < maxConns; i++ {
		dialFrom(t, fmt.Sprintf("127.0.0.%d", 3+i/maxConnsPerIP), addr)
		waitCount(t, s, i+1)
	}
	// alle außer der ältesten sind verbunden: die neue Verbindung verdrängt die älteste ohne CONNECT
	s.mu.Lock()
	for c := range s.conns {
		c.mu.Lock()
		c.connected = c.c.RemoteAddr().String() != first.LocalAddr().String()
		c.mu.Unlock()
	}
	s.mu.Unlock()
	dialFrom(t, "127.0.0.20", addr)
	if !serverClosed(first) {
		t.Fatal("älteste Verbindung ohne CONNECT nicht verdrängt")
	}
	waitCount(t, s, maxConns)
	// jetzt sind alle verbunden: eine weitere wird abgewiesen, kein Sender verdrängt
	s.mu.Lock()
	for c := range s.conns {
		c.mu.Lock()
		c.connected = true
		c.mu.Unlock()
	}
	s.mu.Unlock()
	if !serverClosed(dialFrom(t, "127.0.0.21", addr)) {
		t.Fatal("verbundener Sender verdrängt")
	}
}
