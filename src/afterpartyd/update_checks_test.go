package main

import (
	"afterparty/esphomeapi"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// countChecks: Prüfungen zählen statt fragen; block hält jede an, bis er geschlossen wird.
func countChecks(u *updater, block chan struct{}) (calls, maxPar *int32) {
	var n, cur, mx int32
	u.fetch = func() (updateInfo, error) {
		atomic.AddInt32(&n, 1)
		c := atomic.AddInt32(&cur, 1)
		for {
			m := atomic.LoadInt32(&mx)
			if c <= m || atomic.CompareAndSwapInt32(&mx, m, c) {
				break
			}
		}
		if block != nil {
			<-block
		}
		atomic.AddInt32(&cur, -1)
		return updateInfo{Current: "v1.0.4", Channel: "stable"}, nil
	}
	return &n, &mx
}

func waitChecks(t *testing.T, n *int32, want int32) {
	t.Helper()
	for i := 0; i < 200 && atomic.LoadInt32(n) < want; i++ {
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(20 * time.Millisecond)
	if got := atomic.LoadInt32(n); got != want {
		t.Fatalf("%d Prüfungen, erwartet %d", got, want)
	}
}

// Das Melden der Zustände an Home Assistant (alle 30 s und bei jedem Ereignis) fragt nie nach Updates; nur das
// Abonnieren beim Verbinden, höchstens alle 10 Minuten.
func TestStatePushDoesNotCheck(t *testing.T) {
	ta, s := esphomeSetup(t, "")
	u := newUpdater(ta.app)
	n, _ := countChecks(u, nil)
	ta.app.updates = u
	for i := 0; i < 5; i++ {
		s.pushStates()
	}
	waitChecks(t, n, 0)
	s.States()
	waitChecks(t, n, 1)
	s.States()
	waitChecks(t, n, 1)
}

// Eine Prüfung beim Verbinden verschiebt den Plan nicht (sonst liefe er nie); nur die geplante setzt die nächste.
func TestConnectCheckKeepsSchedule(t *testing.T) {
	ta, _, _ := autoSetup(t)
	u := newUpdater(ta.app)
	n, _ := countChecks(u, nil)
	next := u.next
	u.Trigger()
	waitChecks(t, n, 1)
	u.Check()
	if !u.next.Equal(next) {
		t.Fatalf("Plan verschoben: %s statt %s", u.next, next)
	}
	u.tick(next)
	if !u.next.After(next.Add(23 * time.Hour)) {
		t.Fatalf("geplante Prüfung setzt die nächste nicht: %s", u.next)
	}
}

// Prüfungen laufen nie gleichzeitig; ein Anstoß beim Verbinden, während eine läuft, entfällt.
func TestChecksDoNotOverlap(t *testing.T) {
	ta, _, _ := autoSetup(t)
	u := newUpdater(ta.app)
	block := make(chan struct{})
	n, mx := countChecks(u, block)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); u.Check() }()
	waitChecks(t, n, 1)
	u.Trigger()
	u.Trigger()
	go func() { defer wg.Done(); u.Check() }()
	time.Sleep(30 * time.Millisecond)
	close(block)
	wg.Wait()
	time.Sleep(30 * time.Millisecond)
	if *mx != 1 {
		t.Fatalf("%d Prüfungen gleichzeitig", *mx)
	}
	if got := atomic.LoadInt32(n); got != 2 {
		t.Fatalf("%d Prüfungen, erwartet 2 (die Anstöße beim Verbinden entfallen)", got)
	}
}

// Status: nach einer Prüfung ohne neue Version "up to date" (nicht "unknown"); eine Meldung vom Start (Rückfall,
// installiert) bleibt stehen, bis es Neues gibt.
func TestUpdateStatusUpToDate(t *testing.T) {
	ta, _, _ := autoSetup(t)
	u := newUpdater(ta.app)
	countChecks(u, nil)
	u.Check()
	if st := u.Status(); st != "up to date (v1.0.4)" {
		t.Fatalf("Status %q", st)
	}
	u.status, u.notice = "rolled back from v1.0.5 to v1.0.4: x", true
	u.Check()
	if st := u.Status(); st != "rolled back from v1.0.5 to v1.0.4: x" {
		t.Fatalf("Meldung vom Start überschrieben: %q", st)
	}
}

// Mit UPDATE_CHECK="off" (Updates mit install.sh oder rollout.sh) setzte nach einem Neustart nichts den Zustand: Home
// Assistant zeigte "unbekannt". Jetzt sagt er, dass die Prüfung aus ist, mit der laufenden Fassung; eine Meldung vom
// Start geht vor.
func TestUpdateStatusCheckOff(t *testing.T) {
	old := dataDir
	dataDir = t.TempDir()
	t.Cleanup(func() { dataDir = old })
	os.WriteFile(filepath.Join(dataDir, "VERSION"), []byte("v1.0.4\n"), 0o644)
	ta, s := esphomeSetup(t, "")
	ta.cfg.Set(map[string]string{"UPDATE_CHECK": "off"})
	u := newUpdater(ta.app)
	ta.app.updates = u
	shown := func() string {
		return findEntity(s, "update_status").state().(*esphomeapi.TextSensorStateResponse).State
	}
	if st := shown(); st != "release check off (v1.0.4)" {
		t.Fatalf("Status nach dem Start %q", st)
	}
	u.fetch = func() (updateInfo, error) { return updateInfo{Current: "v1.0.4", CheckOff: true}, nil }
	u.Check()
	if st := shown(); st != "release check off (v1.0.4)" {
		t.Fatalf("Status nach der Prüfung %q", st)
	}
	u.status, u.notice = "installed v1.0.4", true
	if st := shown(); st != "installed v1.0.4" {
		t.Fatalf("Meldung vom Start überdeckt: %q", st)
	}
	if st := u.Status(); st != "installed v1.0.4" {
		t.Fatalf("Weboberfläche: %q", st)
	}
}

// Home Assistant nimmt höchstens 255 Zeichen als Zustand eines Sensors; ein längerer Status (lange Fehlermeldung) käme
// nicht an. Er wird gekürzt, an einer Zeichengrenze.
func TestUpdateStatusFitsHA(t *testing.T) {
	ta, s := esphomeSetup(t, "")
	u := newUpdater(ta.app)
	ta.app.updates = u
	u.status = "installing v1.0.5 failed: " + strings.Repeat("Prüfung ", 60)
	st := findEntity(s, "update_status").state().(*esphomeapi.TextSensorStateResponse).State
	if n := len([]rune(st)); n > 255 || !strings.HasPrefix(st, "installing v1.0.5 failed: Prüfung") || !strings.HasSuffix(st, "…") {
		t.Fatalf("%d Zeichen: %q", n, st)
	}
}

// Only test versions published: the release page answers 404. The status says so instead of "check failed"; other answers
// still are failures.
func TestUpdateStatusNoRelease(t *testing.T) {
	code := http.StatusNotFound
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) { rw.WriteHeader(code) }))
	t.Cleanup(srv.Close)
	ta := newTestApp(t, "2026-01-05 08:00:00")
	ta.st.Update(func(s *Settings) { s.Update.URL = srv.URL + "/latest" })
	u := newUpdater(ta.app)
	u.Check()
	if st := u.Status(); !strings.HasPrefix(st, "no finished release found") || u.checkErr || u.channelSeen() != "stable" {
		t.Fatalf("%q, failed %v, channel %q", st, u.checkErr, u.channelSeen())
	}
	code = http.StatusInternalServerError
	u.Check()
	if st := u.Status(); !strings.HasPrefix(st, "check failed") || !u.checkErr {
		t.Fatalf("%q, failed %v", st, u.checkErr)
	}
}
