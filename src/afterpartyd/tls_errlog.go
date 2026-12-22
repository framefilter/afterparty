package main

import (
	"fmt"
	"io"
	"log"
	"net"
	"strings"
	"sync"
	"time"
)

// tlsErrorFilter gibt die Fehlerzeilen des HTTP-Servers weiter, aber "TLS handshake error" nur einmal je Adresse und
// Stunde: ein Browser, der das eigene Zertifikat ablehnt, versucht es mehrmals je Minute und füllte sonst das
// Protokoll (und den Flash). Die nächste Zeile nach der Stunde nennt die Zahl der unterdrückten.
type tlsErrorFilter struct {
	out  io.Writer
	now  func() time.Time
	mu   sync.Mutex
	seen map[string]*tlsErrSeen
}

type tlsErrSeen struct {
	since      time.Time
	suppressed int
}

const tlsErrWindow = time.Hour

func newTLSErrorFilter(out io.Writer, now func() time.Time) *tlsErrorFilter {
	return &tlsErrorFilter{out: out, now: now, seen: map[string]*tlsErrSeen{}}
}

// tlsErrorLog: Logger für http.Server.ErrorLog mit diesem Filter vor der Ausgabe des Standard-Loggers
func tlsErrorLog() *log.Logger {
	return log.New(newTLSErrorFilter(log.Writer(), time.Now), "", log.Flags())
}

func (f *tlsErrorFilter) Write(p []byte) (int, error) {
	line := string(p)
	const marker = "TLS handshake error from "
	i := strings.Index(line, marker)
	if i < 0 {
		return f.out.Write(p)
	}
	addr := line[i+len(marker):]
	if j := strings.Index(addr, ": "); j >= 0 {
		addr = addr[:j]
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	now := f.now()
	s := f.seen[host]
	if s != nil && now.Sub(s.since) < tlsErrWindow {
		s.suppressed++
		return len(p), nil
	}
	if s != nil && s.suppressed > 0 {
		p = []byte(strings.TrimRight(line, "\n") + fmt.Sprintf(" (%d more from %s in the last hour)\n", s.suppressed, host))
	}
	f.seen[host] = &tlsErrSeen{since: now}
	for h, v := range f.seen { // alte Einträge verwerfen, damit die Tabelle nicht wächst
		if now.Sub(v.since) >= 2*tlsErrWindow {
			delete(f.seen, h)
		}
	}
	if _, err := f.out.Write(p); err != nil {
		return 0, err
	}
	return len(line), nil
}
