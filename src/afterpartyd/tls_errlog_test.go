package main

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

// Ein Browser, der das eigene Zertifikat ablehnt, versucht es mehrmals je Minute; jede Zeile im Protokoll
// füllte es in etwa einer Stunde (1 MiB, ältere Meldungen fielen heraus). Je Adresse nur eine Zeile pro Stunde,
// danach mit der Zahl der unterdrückten; andere Zeilen unverändert.
func TestTLSErrorLogLimitsHandshakeErrorsPerAddress(t *testing.T) {
	var out bytes.Buffer
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	w := newTLSErrorFilter(&out, func() time.Time { return now })
	line := func(s string) { w.Write([]byte(s + "\n")) }
	for i := 0; i < 30; i++ {
		line("http: TLS handshake error from 10.0.0.10:5108" + string(rune('0'+i%10)) + ": remote error: tls: bad certificate")
	}
	line("http: TLS handshake error from 10.0.0.11:4000: EOF")
	line("http: panic serving 1.2.3.4:5: boom")
	got := out.String()
	if n := strings.Count(got, "10.0.0.10"); n != 1 {
		t.Fatalf("10.0.0.10: %d Zeilen, erwartet 1:\n%s", n, got)
	}
	if !strings.Contains(got, "10.0.0.11:4000") || !strings.Contains(got, "panic serving") {
		t.Fatalf("andere Zeilen fehlen:\n%s", got)
	}
	out.Reset()
	now = now.Add(61 * time.Minute)
	line("http: TLS handshake error from 10.0.0.10:6000: remote error: tls: bad certificate")
	got = out.String()
	if !strings.Contains(got, "10.0.0.10:6000") || !strings.Contains(got, "29 more from 10.0.0.10 in the last hour") {
		t.Fatalf("nach einer Stunde: %q", got)
	}
}
