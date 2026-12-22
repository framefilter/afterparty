package main

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"testing"
	"time"
)

// fakeNTP: antwortet mit der eigenen Zeit (Abweichung 0).
func fakeNTP(t *testing.T) string {
	c, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	go func() {
		buf := make([]byte, 48)
		for {
			_, addr, err := c.ReadFrom(buf)
			if err != nil {
				return
			}
			resp := make([]byte, 48)
			now := time.Now()
			sec, frac := uint32(now.Unix()+2208988800), uint32(uint64(now.Nanosecond())<<32/1e9)
			for _, o := range []int{32, 40} {
				binary.BigEndian.PutUint32(resp[o:], sec)
				binary.BigEndian.PutUint32(resp[o+4:], frac)
			}
			c.WriteTo(resp, addr)
		}
	}()
	_, port, _ := net.SplitHostPort(c.LocalAddr().String())
	return port
}

// Die Namensauflösung zählt nicht zur Frist der Anfrage: auf dem Lautsprecher dauert die erste Auflösung nach einem
// Neustart der Dienste bis zu 6 s (danach im Zwischenspeicher), die Anfrage selbst höchstens 3 s.
func TestSNTPSlowLookup(t *testing.T) {
	port := fakeNTP(t)
	old := lookupNTP
	t.Cleanup(func() { lookupNTP = old })
	lookupNTP = func(ctx context.Context, host string) ([]string, error) {
		select {
		case <-time.After(3500 * time.Millisecond):
			return []string{"127.0.0.1"}, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	off, err := sntpOffset("ntp.example:" + port)
	if err != nil || off > time.Second || off < -time.Second {
		t.Fatalf("Abweichung %s, Fehler %v", off, err)
	}
}

// Nach einer gescheiterten Messung bald wieder messen, nicht erst in 30 Minuten (bis dahin gälte die Uhr als nicht
// bestätigt, und die nächtliche Installation wartete).
func TestClockRecheckAfterError(t *testing.T) {
	if d := clockRecheck(errors.New("timeout")); d != time.Minute {
		t.Fatalf("nach Fehler %s", d)
	}
	if d := clockRecheck(nil); d != 30*time.Minute {
		t.Fatalf("nach Messung %s", d)
	}
}
