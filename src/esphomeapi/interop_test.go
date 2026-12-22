package esphomeapi

import (
	"encoding/base64"
	"net"
	"os"
	"os/exec"
	"testing"
	"time"
)

// Mit aioesphomeapi (dem Client von Home Assistant): Verbindung, Handschlag, Geräteinfo, Entitäten, Zustände,
// Befehl, falscher Schlüssel und Klartext abgewiesen. Läuft, wenn ESPHOME_PY auf ein Python mit aioesphomeapi zeigt
// (tests/esphome/run.sh legt es an).
func TestWithAioesphomeapi(t *testing.T) {
	py := os.Getenv("ESPHOME_PY")
	if py == "" {
		t.Skip("ESPHOME_PY nicht gesetzt (tests/esphome/run.sh)")
	}
	_, d, addr := startServer(t, testPSK, nil)
	host, port, _ := net.SplitHostPort(addr)
	cmd := exec.Command(py, "../../tests/esphome/protocol_client.py", host, port, base64.StdEncoding.EncodeToString(testPSK))
	out, err := cmd.CombinedOutput()
	t.Logf("%s", out)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	d.mu.Lock()
	defer d.mu.Unlock()
	found := false
	for _, m := range d.got {
		if sc, ok := m.(*SwitchCommandRequest); ok && sc.Key == 7 && !sc.State {
			found = true
		}
	}
	if !found {
		t.Fatalf("Befehl nicht angekommen: %+v", d.got)
	}
}
