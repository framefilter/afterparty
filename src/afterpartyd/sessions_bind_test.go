package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// DEV-2: Sitzungen gelten nur für das Passwort, mit dem sie entstanden. Ein Zurücksetzen außerhalb der Oberfläche
// (scripts/set-web-password.sh, afterpartyd -set-password) beendet sie beim nächsten Start von afterpartyd.
func TestSessionsEndOnOutOfBandPasswordReset(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sessions.json")
	a := newLoginState(hashPassword("altes-passwort-1"))
	a.load(path)
	a.mu.Lock()
	a.sessions[tokenKey("sitzung")] = time.Now().Add(time.Hour)
	a.saveLocked()
	a.mu.Unlock()

	same := newLoginState(a.hash)
	same.load(path)
	if len(same.sessions) != 1 {
		t.Fatal("Neustart mit demselben Passwort meldet ab")
	}
	other := newLoginState(hashPassword("neues-passwort-1"))
	other.load(path)
	if len(other.sessions) != 0 {
		t.Fatal("Sitzung überlebt ein neues Passwort")
	}
	// ältere Ablage ohne Bindung an das Passwort: nicht übernommen
	os.WriteFile(path, []byte(`{"`+tokenKey("alt")+`":"2099-01-01T00:00:00Z"}`), 0o600)
	again := newLoginState(a.hash)
	again.load(path)
	if len(again.sessions) != 0 {
		t.Fatal("ungebundene Sitzung übernommen")
	}
}

// DEV-2: Eine Sicherung enthält keine Sitzungen, und eine ältere Sicherung mit sessions.json bringt sie nicht zurück.
func TestRestoreBringsNoSessions(t *testing.T) {
	src := t.TempDir()
	dataDir = src
	t.Cleanup(func() { dataDir = "/data/afterparty" })
	os.WriteFile(filepath.Join(src, "config"), []byte("DEVICE_NAME=\"A\"\n"), 0o600)
	os.WriteFile(filepath.Join(src, "sessions.json"), []byte(`{"x":"y"}`), 0o600)
	var buf bytes.Buffer
	if err := writeBackup(&buf); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(gunzipAll(t, buf.Bytes()), []byte("sessions.json")) {
		t.Fatal("Sitzungen in der Sicherung")
	}
	dst := t.TempDir()
	dataDir = dst
	if _, err := restoreBackup(bytes.NewReader(mkTarGz(t, map[string]string{"config": "x", "sessions.json": `{"k":"v"}`}))); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dst, "sessions.json")); err == nil {
		t.Fatal("Sitzungen aus der Sicherung zurückgeschrieben")
	}
}

func gunzipAll(t *testing.T, b []byte) []byte {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	out, _ := io.ReadAll(zr)
	return out
}

// Kennung der Ablage in zwei Schritten (FORK_NOTES.md, "Session salt"): Release 6 nahm die Kennung mit dem früheren
// Namen an und schrieb sie gleich neu. Ab Release 7 gilt nur die neue; eine Ablage mit der alten endet (einmal anmelden).
func TestSessionBindNewSaltOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sessions.json")
	l := newLoginState(hashPassword("passwort-123"))
	h := sha256.Sum256([]byte("leucht" + "feuer-sessions\x00" + l.hash))
	b, _ := json.Marshal(sessionFile{Bind: hex.EncodeToString(h[:16]), Sessions: map[string]time.Time{tokenKey("s"): time.Now().Add(time.Hour)}})
	os.WriteFile(path, b, 0o600)
	l.load(path)
	if len(l.sessions) != 0 {
		t.Fatal("Sitzung mit der alten Kennung angenommen")
	}
	n := sha256.Sum256([]byte("afterparty-sessions\x00" + l.hash))
	if l.bindTag() != hex.EncodeToString(n[:16]) {
		t.Fatal("Kennung nicht mit dem neuen Namen gebildet")
	}
}
