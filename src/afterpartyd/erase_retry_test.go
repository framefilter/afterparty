package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// withNetProgram: ein Herstellerprogramm für das WLAN (außerhalb des geleerten Bereichs) und die Prüfung über getenv.
func withNetProgram(t *testing.T, f *eraseFixture) {
	t.Helper()
	f.spec.Network = []string{filepath.Join(t.TempDir(), "SetFacDefault")}
	os.WriteFile(f.spec.Network[0], []byte("#!/bin/sh\n"), 0o755)
	f.spec.NetCheck, f.spec.NetKeys = []string{"getenv"}, []string{"ssid", "passphrase", "HN_SSID_0"}
}

// Bleibt beim Löschen etwas, ist es nicht fertig: Merker bleibt auf "files" mit Zähler, Neustart, der nächste Start
// versucht es wieder. Nach drei Versuchen steht "incomplete" fest, das WLAN bleibt, nie "done". Gelöscht wird vor
// dem Zurücksetzen der config.
func TestEraseRetriesWhenSomethingStays(t *testing.T) {
	f := newEraseFixture(t)
	withNetProgram(t, f)
	writeEraseMarker(f.dir, "files", 0)
	for try := 1; try <= eraseFileTries; try++ {
		fr := &fakeRunner{env: map[string]string{"ssid": "Zuhause"}, remove: soundsStay(t, f, try == 1)}
		if err := f.runner(fr).proceed(); err != nil {
			t.Fatal(err)
		}
		checkRetry(t, f, fr, try)
	}
	if r := readEraseResult(f.dir); r.Kind != resultIncomplete || !strings.Contains(r.Reason, "Wi-Fi was left") {
		t.Fatalf("Ergebnis: %+v", r)
	}
	if b, _ := os.ReadFile(filepath.Join(f.dir, "hook.log")); !strings.Contains(string(b), "NOT COMPLETE") || strings.Contains(string(b), "done:") {
		t.Fatalf("hook.log: %s", b)
	}
}

// soundsStay: Löschen, bei dem sounds/ bleibt; first: dabei muss die config noch die alte sein.
func soundsStay(t *testing.T, f *eraseFixture, first bool) func(string) error {
	return func(p string) error {
		if b, _ := os.ReadFile(filepath.Join(f.dir, "config")); first && !strings.Contains(string(b), "Küche") {
			t.Errorf("config zurückgesetzt, bevor alles gelöscht war (%s)", p)
		}
		if filepath.Base(p) == "sounds" {
			return errors.New("read-only file system")
		}
		return os.RemoveAll(p)
	}
}

func checkRetry(t *testing.T, f *eraseFixture, fr *fakeRunner, try int) {
	t.Helper()
	if strings.Contains(strings.Join(fr.cmds, "\n"), "SetFacDefault") {
		t.Fatalf("Versuch %d: WLAN gelöscht, obwohl Dateien blieben", try)
	}
	if fr.reboots != 1 {
		t.Fatalf("Versuch %d: %d Neustarts", try, fr.reboots)
	}
	ph, n, ok := readEraseMarker(f.dir)
	last := try == eraseFileTries
	if last && ok {
		t.Fatal("Merker nach dem letzten Versuch")
	}
	if !last && (!ok || ph != "files" || n != try || readEraseResult(f.dir).Kind != "") {
		t.Fatalf("Versuch %d: Merker %v %s %d, Ergebnis %+v", try, ok, ph, n, readEraseResult(f.dir))
	}
}

// Ein Verzeichnis, das sich nicht lesen lässt, zählt als nicht gelöscht (sein Inhalt bliebe), auch in der Probe.
func TestEraseUnreadableDirectoryIsAFailure(t *testing.T) {
	f := newEraseFixture(t)
	withNetProgram(t, f)
	old := eraseReadDir
	t.Cleanup(func() { eraseReadDir = old })
	eraseReadDir = func(p string) ([]os.DirEntry, error) {
		if p == filepath.Join(f.dir, "bluez") {
			return nil, errors.New("input/output error")
		}
		return old(p)
	}
	p := buildErasePlan(f.dir, f.spec)
	if len(p.Errors) != 1 || !strings.Contains(p.Errors[0], "input/output error") {
		t.Fatalf("Fehler im Plan: %v", p.Errors)
	}
	var out strings.Builder
	p.print(&out, f.spec)
	if !strings.Contains(out.String(), "CANNOT READ") {
		t.Fatalf("Probe:\n%s", out.String())
	}
	writeEraseMarker(f.dir, "files", 0)
	fr := &fakeRunner{env: map[string]string{}}
	f.runner(fr).proceed()
	if ph, n, _ := readEraseMarker(f.dir); ph != "files" || n != 1 || fr.reboots != 1 {
		t.Fatalf("Merker %s %d, Neustarts %d", ph, n, fr.reboots)
	}
}

// Nach dem Neustart durch das Herstellerprogramm: Einstellung für Einstellung. Leer: fertig. Noch der alte Wert:
// gescheitert, noch ein Versuch. Ein Teil alt, ein Teil neu: nie fertig, aber nichts mehr gelöscht (das Neue bleibt).
// Neu eingerichtet: fertig, nichts gelöscht. Nicht lesbar: ehrlich "nicht bestätigt".
func TestEraseChecksTheWiFiIsGone(t *testing.T) {
	cases := []struct {
		name      string
		after     map[string]string
		kind      string
		netAgain  bool
		markerNow string
		reason    string
	}{
		{"leer", map[string]string{"ssid": ""}, resultDone, false, "", ""},
		{"unverändert", map[string]string{"ssid": "Zuhause", "passphrase": "geheimnis"}, "", true, "wifi-failed", ""},
		{"nur die Liste alt", map[string]string{"HN_SSID_0": "Zuhause"}, "", true, "wifi-failed", ""},
		{"neu eingerichtet", map[string]string{"ssid": "Neu", "passphrase": "anders"}, resultDone, false, "", ""},
		{"neu, alte Liste blieb", map[string]string{"ssid": "Neu", "passphrase": "anders", "HN_SSID_0": "Zuhause"}, resultWifiKept, false, "", "HN_SSID_0"},
		{"gleiches Netz, neues Passwort", map[string]string{"ssid": "Zuhause", "passphrase": "anders"}, resultWifiKept, false, "", "ssid"},
		{"nicht lesbar", nil, resultWifiKept, false, "", "could not confirm"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newEraseFixture(t)
			withNetProgram(t, f)
			writeEraseMarker(f.dir, "files", 0)
			before := &fakeRunner{env: map[string]string{"ssid": "Zuhause", "passphrase": "geheimnis", "HN_SSID_0": "Zuhause"}}
			f.runner(before).proceed() // löscht, merkt sich das WLAN, ruft das Programm, das (hier) nicht neu startet
			b, _ := os.ReadFile(filepath.Join(f.dir, eraseNetBeforeName))
			if strings.Contains(string(b), "Zuhause") || strings.Contains(string(b), "geheimnis") || strings.Count(string(b), "\n") != 4 {
				t.Fatalf("Fingerabdrücke: %q", b)
			}
			writeEraseMarker(f.dir, "wifi", 1) // wie nach einem Neustart durch das Programm
			fr := &fakeRunner{env: c.after}
			if err := f.runner(fr).proceed(); err != nil {
				t.Fatal(err)
			}
			ran := strings.Contains(strings.Join(fr.cmds, "\n"), "SetFacDefault")
			ph, n, _ := readEraseMarker(f.dir)
			res := readEraseResult(f.dir)
			if ran != c.netAgain || ph != c.markerNow || res.Kind != c.kind || !strings.Contains(res.Reason, c.reason) {
				t.Fatalf("noch einmal %v, Merker %q %d, Ergebnis %+v", ran, ph, n, res)
			}
			if c.kind != "" {
				if _, err := os.Stat(filepath.Join(f.dir, eraseNetBeforeName)); err == nil {
					t.Fatal("Fingerabdrücke nicht entfernt")
				}
			}
		})
	}
}

func TestLibreValue(t *testing.T) {
	for out, want := range map[string][2]any{
		"ENV: Value found ssid : Zuhause \n":    {"Zuhause", true},
		"ENV: Value found ssid : \n":            {"", true},
		"x\nENV: ERROR ssid not found \n":       {"", true},
		"ENV : Enter a vaild ENV name.":         {"", false},
		"ENV: Value found ssid2 : andere\n":     {"", false},
		"ENV : testenv app closed successfully": {"", false},
	} {
		v, ok := libreValue(out, "ssid")
		if v != want[0] || ok != want[1] {
			t.Errorf("%q: %q %v", out, v, ok)
		}
	}
}

// SetFacDefault löscht im NAND und startet neu; auf dem Gerät dauerte das fast so lange wie die 30 s für die anderen
// Programme. Mitten im Löschen abgebrochen bliebe das WLAN stehen.
func TestEraseVendorProgramGetsTime(t *testing.T) {
	f := newEraseFixture(t)
	withNetProgram(t, f)
	fr := &fakeRunner{}
	if err := f.runner(fr).network(1); err != nil {
		t.Fatal(err)
	}
	if fr.netLimit < 2*time.Minute {
		t.Fatalf("Herstellerprogramm nach %v abgebrochen", fr.netLimit)
	}
}

// SetFacDefault und getenv lesen die Android-Eigenschaften über einen Deskriptor, den init öffnet und vererbt
// (ANDROID_PROPERTY_WORKSPACE=9,…); ohne ihn hängen sie. Er muss durch afterpartyd bis zu ihnen durchkommen.
func TestEraseProgramsInheritDescriptors(t *testing.T) {
	p := filepath.Join(t.TempDir(), "props")
	if err := os.WriteFile(p, []byte("props"), 0o600); err != nil {
		t.Fatal(err)
	}
	fh, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer fh.Close()
	fd, err := syscall.Dup(int(fh.Fd())) // ohne CLOEXEC, wie geerbt
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.Close(fd)
	link := fmt.Sprintf("/proc/self/fd/%d", fd)
	if out, err := runOutput([]string{"cat", link}); out != "props" {
		t.Errorf("lesen: %q %v", out, err)
	}
	if err := runTimed([]string{"grep", "-q", "props", link}, time.Minute); err != nil {
		t.Errorf("löschen: %v", err)
	}
}
