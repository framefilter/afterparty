package main

import (
	"bufio"
	"context"
	"encoding/json"
	"maps"
	"net"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// standIn: Zielgerät nur für die Tests, ohne Erweiterungen (keine Hersteller-Software, Tasten, Leuchtring). Es zeigt,
// dass die Schnittstelle (registerTarget, Fähigkeiten, Auswahl) nicht am Invoke hängt.
var standIn = target{ID: "standin", Package: "standin-arm64", Manufacturer: "Test", Model: "Stand-in",
	DefaultName: "Stand-in", MixerCard: "0", newVolume: func(a *app) audioCtl { return &fakeVol{vol: 30} }}

// withStandIn: standIn für die Dauer eines Tests anmelden.
func withStandIn(t *testing.T) {
	t.Helper()
	old := hw
	registerTarget(standIn)
	t.Cleanup(func() { delete(targets, standIn.ID); hw = old })
}

func TestTargetsAndCapabilities(t *testing.T) {
	inv := targets["invoke"]
	if hw.ID != "invoke" {
		t.Fatalf("Standard-Zielgerät %q", hw.ID)
	}
	if c := strings.Join(inv.capabilities(), ","); c != "buttons,ring,vendorSounds,vendorVolume" {
		t.Fatalf("Invoke kann: %s", c)
	}
	// Nur der Invoke ist angemeldet; ein TARGET="generic" aus einer alten config fällt auf ihn zurück.
	if len(targets) != 1 {
		t.Fatalf("Zielgeräte: %v", slices.Collect(maps.Keys(targets)))
	}
	old := hw
	t.Cleanup(func() { hw = old })
	selectTarget("generic")
	if hw.ID != "invoke" {
		t.Fatalf("generic gewählt: %q", hw.ID)
	}
	withStandIn(t)
	if c := targets["standin"].capabilities(); len(c) != 0 {
		t.Fatalf("Stand-in kann: %v", c)
	}
	selectTarget("STANDIN")
	if hw.ID != "standin" || hw.has("ring") {
		t.Fatalf("Auswahl: %+v", hw.ID)
	}
	selectTarget("toaster") // unbekannt: bleibt
	if hw.ID != "standin" {
		t.Fatal("unbekanntes Ziel übernommen")
	}
}

// Invoke: der Regler der Hersteller-Software (audio-ui) wird auf "Afterparty Music" gespiegelt.
func TestMixerMirrorsVendorVolume(t *testing.T) {
	m := &fakeMixer{ctl: map[string]int{"system": 120, "Afterparty Music": 0, "Afterparty Announce": 0}}
	x := newMixSync(m)
	x.sync(true)
	if m.ctl["Afterparty Music"] != 120 {
		t.Fatalf("Spiegel: %v", m.ctl)
	}
}

// Lokaler Bus: Ereignisse (Lautstärke zuerst, dann Vorrang, Tasten) und Befehle (Lautstärke, Quelle, Ring).
func TestLocalBus(t *testing.T) {
	ta := newTestApp(t, "2026-10-05 07:00:00")
	led := &fakeLED{}
	ta.app.led = led
	sock := filepath.Join(t.TempDir(), "bus.sock")
	go ta.bus.Serve(sock)
	hc := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", sock)
	}}}
	var resp *http.Response
	var err error
	for i := 0; i < 50; i++ {
		if resp, err = hc.Get("http://bus/events"); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	rd := bufio.NewReader(resp.Body)
	next := func() (string, map[string]any) {
		t.Helper()
		var ev string
		for {
			line, err := rd.ReadString('\n')
			if err != nil {
				t.Fatal(err)
			}
			line = strings.TrimRight(line, "\n")
			if strings.HasPrefix(line, "event: ") {
				ev = line[7:]
			} else if strings.HasPrefix(line, "data: ") {
				var d map[string]any
				json.Unmarshal([]byte(line[6:]), &d)
				return ev, d
			}
		}
	}
	if ev, d := next(); ev != "volume" || d["volume"] != float64(30) {
		t.Fatalf("erstes Ereignis: %s %v", ev, d)
	}
	post := func(path, body string) {
		t.Helper()
		r, err := hc.Post("http://bus"+path, "application/json", strings.NewReader(body))
		if err != nil || r.StatusCode != 200 {
			t.Fatalf("%s: %v %v", path, r.Status, err)
		}
	}
	post("/volume", `{"volume":55}`)
	if ta.vol.level() != 55 {
		t.Fatalf("Lautstärke %d", ta.vol.level())
	}
	post("/source", `{"name":"cast","state":"playing","title":"Lied"}`)
	if ta.src.Active() != "cast" {
		t.Fatalf("Quelle: %q", ta.src.Active())
	}
	if ev, d := next(); ev != "claim" || d["source"] != "cast" {
		t.Fatalf("Vorrang: %s %v", ev, d)
	}
	ta.onButton("bluetooth", "short")
	if ev, d := next(); ev != "button" || d["name"] != "bluetooth" {
		t.Fatalf("Taste: %s %v", ev, d)
	}
	post("/ring", `{"animation":"bt_open"}`)
	if len(led.anims) != 1 || led.anims[0] != "bt_open" {
		t.Fatalf("Ring: %v", led.anims)
	}
}

// Die Konfigurationsdatei der Hersteller-Software darf nur auf dem Invoke per Update ersetzt werden.
func TestUpdateFilesPerTarget(t *testing.T) {
	old := hw
	t.Cleanup(func() { hw = old })

	hw = targets["invoke"]
	if !allowedUpdatePath("podium.conf") {
		t.Fatal("Invoke: podium.conf nicht erlaubt")
	}

	withStandIn(t)
	hw = targets["standin"]
	if allowedUpdatePath("podium.conf") {
		t.Fatal("Stand-in: podium.conf erlaubt")
	}
	if !allowedUpdatePath("hook.sh") {
		t.Fatal("Stand-in: hook.sh nicht erlaubt")
	}
	// Dateien des früheren Pakets für beliebiges Linux gehören in kein Paket mehr
	for _, p := range []string{"setup.sh", "afterparty.service", "config.example", "ARCH"} {
		if allowedUpdatePath(p) {
			t.Errorf("%s erlaubt", p)
		}
	}
}
