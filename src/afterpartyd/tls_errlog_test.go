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
	}
	line("http: panic serving 1.2.3.4:5: boom")
	got := out.String()
	}
		t.Fatalf("andere Zeilen fehlen:\n%s", got)
	}
	out.Reset()
	now = now.Add(61 * time.Minute)
	got = out.String()
		t.Fatalf("nach einer Stunde: %q", got)
	}
}
