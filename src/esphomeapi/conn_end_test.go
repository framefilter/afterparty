package esphomeapi

import (
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// Wenn Home Assistant die Verbindung beendet, steht der Grund im Protokoll: Abmeldung oder Lesefehler/Ende.
// Vorher wurde ein Abbruch stumm geschluckt, und ein Aussetzer der Verbindung ließ sich nicht erklären.
func TestConnectionEndIsLogged(t *testing.T) {
	for _, tc := range []struct {
		name string
		end  func(c *testClient)
		want string
	}{
		{"Abmeldung", func(c *testClient) { c.write(&DisconnectRequest{}); time.Sleep(100 * time.Millisecond) }, "asked to disconnect"},
		{"Verbindung zu", func(c *testClient) { c.Close() }, "ended (EOF)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _, addr := startServer(t, testPSK)
			var mu sync.Mutex
			var lines []string
			s.Logf = func(f string, a ...any) { mu.Lock(); lines = append(lines, fmt.Sprintf(f, a...)); mu.Unlock() }
			c, err := dialTest(t, addr, testPSK)
			if err != nil {
				t.Fatal(err)
			}
			c.write(&HelloRequest{ClientInfo: "test", APIVersionMajor: 1, APIVersionMinor: 10})
			c.read(t)
			tc.end(c)
			deadline := time.Now().Add(3 * time.Second)
			for time.Now().Before(deadline) {
				mu.Lock()
				all := strings.Join(lines, "\n")
				mu.Unlock()
				if strings.Contains(all, tc.want) {
					return
				}
				time.Sleep(20 * time.Millisecond)
			}
			mu.Lock()
			defer mu.Unlock()
			t.Fatalf("kein %q im Protokoll: %q", tc.want, lines)
		})
	}
}

// Home Assistant pingt nur, solange vom Gerät nichts kommt (aioesphomeapi verwirft den fälligen Ping bei jeder
// Nachricht des Geräts). Schickt das Gerät laufend Zustände, schweigt Home Assistant, und die Leerlaufgrenze trennte
// eine gesunde Verbindung (Soak: "i/o timeout", Sprachassistent kurz getrennt). Das Gerät fragt darum selbst nach.
func TestDevicePingsQuietHomeAssistant(t *testing.T) {
	for _, tc := range []struct {
		name   string
		answer bool
	}{{"antwortet", true}, {"antwortet nicht", false}} {
		t.Run(tc.name, func(t *testing.T) {
			s, _, addr := startServer(t, testPSK)
			s.mu.Lock()
			s.pingAfter, s.idle = 100*time.Millisecond, 400*time.Millisecond
			s.mu.Unlock()
			c, err := dialTest(t, addr, testPSK)
			if err != nil {
				t.Fatal(err)
			}
			c.write(&HelloRequest{ClientInfo: "test", APIVersionMajor: 1, APIVersionMinor: 10})
			c.read(t)
			pings, end := 0, time.Now().Add(1200*time.Millisecond)
			for time.Now().Before(end) {
				typ, _, err := c.Recv(time.Until(end))
				if ne := net.Error(nil); tc.answer && errors.As(err, &ne) && ne.Timeout() {
					break // Ende des eigenen Lesefensters
				}
				if err != nil {
					if !tc.answer && pings == 1 {
						return // ohne Antwort: nach einem Ping und der Leerlaufgrenze getrennt
					}
					t.Fatalf("nach %d Pings: %v", pings, err)
				}
				if typ == (PingRequest{}).ID() {
					pings++
					if tc.answer {
						c.write(&PingResponse{})
					}
				}
			}
			if !tc.answer {
				t.Fatalf("Verbindung ohne Antwort nicht getrennt (%d Pings)", pings)
			}
			if pings < 3 {
				t.Fatalf("nur %d Pings des Geräts in 1,2 s", pings)
			}
			c.write(&PingRequest{})
			typ, _ := c.read(t)
			for typ == (PingRequest{}).ID() { // ein Ping des Geräts kann der Antwort zuvorkommen
				typ, _ = c.read(t)
			}
			if typ != (PingResponse{}).ID() {
				t.Fatalf("Verbindung nach den Pings nicht mehr gesund: Typ %d", typ)
			}
		})
	}
}
