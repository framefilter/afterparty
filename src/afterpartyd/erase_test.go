package main

import (
	"bufio"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// eraseFixture: ein Lautsprecher im Kleinen. root = /data, dir = /data/afterparty mit Paket (Prüfsummenliste),
// Einstellungen, Schlüsseln, Kopplungen und Protokollen; daneben Daten der Hersteller-Software.
type eraseFixture struct {
	root, dir string
	spec      *eraseSpec
	keep      map[string]string // Pfad (relativ zu root) -> Inhalt, der bleiben muss
	gone      []string          // Pfade (relativ zu root), die weg sein müssen
}

func newEraseFixture(t *testing.T) *eraseFixture {
	t.Helper()
	root := filepath.Join(t.TempDir(), "data")
	f := &eraseFixture{root: root, dir: filepath.Join(root, "afterparty"), keep: map[string]string{}}
	pkg := []string{"bin/afterpartyd", "hook.sh", "target.sh", "VERSION", "services/afterpartyd.sh", "bluez/bin/bluetoothd",
		"tidal/bin/tidal_connect_application", "share/wake/okay_nabu.tflite"}
	var man strings.Builder
	for _, p := range pkg {
		f.put(t, "afterparty/"+p, "paket "+p, true)
		fmt.Fprintf(&man, "%x 755 ./%s\n", sha256.Sum256([]byte(p)), p)
	}
	f.put(t, "afterparty/"+manifestRel, man.String(), true)
	for _, p := range []string{".prev/bin/afterpartyd", "update-pending", "update-rolledback", "host_ed25519", "host_ed25519.pub",
		"host_ecdsa", "disable-adb", "dnsmasq.conf.orig"} {
		f.put(t, "afterparty/"+p, "bleibt "+p, true)
	}
	for _, p := range []string{"afterpartyd.json", ".prev/config", ".prev/authorized_keys", ".prev/esphome.key", "afterpartyd.json.prev", "sessions.json", "tokens.json", "secret.key",
		"esphome.key", "web-tls.crt", "web-tls.key", "acme/certificates/x.crt", "initial-password", "wake-custom/hey.tflite",
		"sounds/vendor.map", "sounds/tone-alarm.wav", "librespot-cache/credentials.json", "sendspin/.config/id",
		"sendspin-cli/key", "hostname", "output.conf", "ports.local", "ports.afterpartyd", "firewall-from.confirmed",
		"hook.log", "hook.log.1", "config.bak", "alarm-state.json", "alarm-volume.json", "tidal/state.json", "bin/sendspin-player.old",
		"unbekannt", "updates/afterparty-9.tar.gz", "quiet-boot", "watchdog-unstable"} {
		f.put(t, "afterparty/"+p, "geheim "+p, false)
	}
	f.put(t, "afterparty/log/afterpartyd.log", "x", false)
	f.put(t, "afterparty/bluez/var/lib/bluetooth/AA/info", "LinkKey", false)
	f.put(t, "afterparty/bluez/etc/bluetooth/main.conf", "[General]\nName = Küche\nClass = 0x240414\n", false)
	f.put(t, "afterparty/authorized_keys", "ssh-ed25519 AAAA owner\n", false)
	f.put(t, "afterparty/config", "TARGET=\"invoke\"\nDEVICE_NAME=\"Küche\"\nWEB_PASSWORD_HASH=\"pbkdf2-sha256:1:aa:bb\"\n"+
		"ACME_DNS_TOKEN=\"enc:xyz\"\nTIMEZONE=\"Europe/Berlin\"\nUPDATE_PUBKEY=\"schluessel\"\n", false)
	// Hersteller-Software
	for _, p := range []string{"wifi/wpa_supplicant.conf", "bluetooth/bt_config.xml", "misc/dhcp/x", "property/persist.sys.x",
		"afterparty-sendspin/home/key", "dnsmasq-hosts", "crash/x"} {
		f.put(t, p, "hersteller "+p, false)
	}
	f.put(t, "dnsmasq.conf", "dhcp-script=/data/afterparty/boot.sh\n", true)
	f.put(t, "afterparty-dns/dnsmasq-resolv.conf", "nameserver 1", true)
	os.Symlink("afterparty", filepath.Join(root, "leuchtfeuer"))
	os.Symlink("/usr/share/zoneinfo/UTC", filepath.Join(root, "localtime"))
	f.gone = append(f.gone, "localtime")
	f.spec = &eraseSpec{VendorData: root, VendorKeep: invokeErase.VendorKeep}
	return f
}

func (f *eraseFixture) put(t *testing.T, rel, body string, keep bool) {
	t.Helper()
	p := filepath.Join(f.root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if keep {
		f.keep[rel] = body
	} else {
		f.gone = append(f.gone, rel)
	}
}

// fakeRunner: zeichnet Programme und Neustarts auf, statt sie auszuführen.
type fakeRunner struct {
	cmds     []string
	reboots  int
	onNet    func() // beim Aufruf des WLAN-Programms (Merker prüfen)
	netErr   error
	netLimit time.Duration // so lange darf das Herstellerprogramm laufen
	// Libre-Einstellungen für NetCheck ("getenv"); nil = Prüfung antwortet nicht verständlich
	env     map[string]string
	remove  func(string) error // nil = os.RemoveAll
	removed []string
}

func (fr *fakeRunner) getenv(k string) string {
	if fr.env == nil {
		return "binder: service not found"
	}
	if v, ok := fr.env[k]; ok {
		return "ENV: Value found " + k + " : " + v + "\n"
	}
	return "ENV: ERROR " + k + " not found\n"
}

func (f *eraseFixture) runner(fr *fakeRunner) *eraseRunner {
	return &eraseRunner{dir: f.dir, run: filepath.Join(f.root, "..", "run"), spec: f.spec,
		exec: func(args []string, limit time.Duration) error {
			fr.cmds = append(fr.cmds, strings.Join(args, " "))
			if len(f.spec.Network) > 0 && args[0] == f.spec.Network[0] {
				fr.netLimit = limit
				if fr.onNet != nil {
					fr.onNet()
				}
				return fr.netErr
			}
			return nil
		},
		query: func(args []string) (string, error) { return fr.getenv(args[len(args)-1]), nil },
		remove: func(p string) error {
			fr.removed = append(fr.removed, p)
			if fr.remove != nil {
				return fr.remove(p)
			}
			return os.RemoveAll(p)
		},
		reboot: func() error { fr.reboots++; return nil }, sleep: func(time.Duration) {}, log: io.Discard}
}

func (f *eraseFixture) check(t *testing.T) {
	t.Helper()
	f.checkKept(t)
	f.checkErased(t)
	f.checkReset(t)
}

func (f *eraseFixture) checkKept(t *testing.T) {
	t.Helper()
	for rel, body := range f.keep {
		if b, err := os.ReadFile(filepath.Join(f.root, rel)); err != nil || string(b) != body {
			t.Errorf("%s nicht behalten: %v %q", rel, err, b)
		}
	}
	if l, err := os.Readlink(filepath.Join(f.root, "leuchtfeuer")); err != nil || l != "afterparty" {
		t.Errorf("Verweis der Umbenennung weg: %v", err)
	}
	for _, d := range []string{"afterparty/log", "afterparty/bluez/var"} {
		if ents, err := os.ReadDir(filepath.Join(f.root, d)); err != nil || len(ents) != 0 {
			t.Errorf("%s: soll leer bleiben: %v %d", d, err, len(ents))
		}
	}
}

func (f *eraseFixture) checkErased(t *testing.T) {
	t.Helper()
	reset := map[string]bool{"afterparty/config": true, "afterparty/authorized_keys": true,
		"afterparty/bluez/etc/bluetooth/main.conf": true, "afterparty/hook.log": true} // hook.log beginnt neu
	for _, rel := range f.gone {
		if _, err := os.Lstat(filepath.Join(f.root, rel)); err == nil && !reset[rel] {
			t.Errorf("%s nicht gelöscht", rel)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(f.dir, "hook.log")); strings.Contains(string(b), "geheim") || !strings.Contains(string(b), eraseLabelEn) {
		t.Errorf("hook.log: %q", b)
	}
}

func (f *eraseFixture) checkReset(t *testing.T) {
	t.Helper()
	cfg := &shellConfig{path: filepath.Join(f.dir, "config")}
	want := map[string]string{"WEB_PASSWORD_HASH": "", "ACME_DNS_TOKEN": "", "DEVICE_NAME": "HK Invoke", "TIMEZONE": "UTC",
		"UPDATE_PUBKEY": "schluessel", "TARGET": "invoke"}
	for k, v := range want {
		if g := cfg.Get(k, ""); g != v {
			t.Errorf("config %s: %q statt %q", k, g, v)
		}
	}
	if b, err := os.ReadFile(filepath.Join(f.dir, "authorized_keys")); err != nil || len(b) != 0 {
		t.Errorf("authorized_keys nicht leer: %v %q", err, b)
	}
	if b, _ := os.ReadFile(filepath.Join(f.dir, "bluez/etc/bluetooth/main.conf")); !strings.Contains(string(b), "Name = HK Invoke\nClass") {
		t.Errorf("Bluetooth-Name: %q", b)
	}
	if _, err := os.Stat(filepath.Join(f.dir, passwordOpenName)); err != nil {
		t.Errorf("Merker für das erste Passwort fehlt")
	}
}

// Was bleibt, was weg ist: Paket, Rücknahme-Kopie, Update-Zustand, Host-Schlüssel und Autostart bleiben; alles
// Eingestellte (auch Unbekanntes) und die Daten der Hersteller-Software sind weg.
func TestEraseKeepsPackageErasesSettings(t *testing.T) {
	f := newEraseFixture(t)
	p := buildErasePlan(f.dir, f.spec)
	if p.Problem != "" || p.Vendor != f.root || p.Package != 9 {
		t.Fatalf("Plan: %q %q %d", p.Problem, p.Vendor, p.Package)
	}
	var out strings.Builder
	p.print(&out, f.spec)
	for _, want := range []string{"keep   9 package files", "reset  config", "erase  esphome.key (Home Assistant",
		"erase  unbekannt (not part of the package)", "erase  wifi/ (vendor data, 1 files)", "keep   dnsmasq.conf",
		"erase  afterparty-sendspin/ (Sendspin identity and pairings"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("Probe ohne %q:\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "geheim") || strings.Contains(out.String(), "Küche") {
		t.Errorf("Probe zeigt Inhalte:\n%s", out.String())
	}
	writeEraseMarker(f.dir, "files", 0)
	fr := &fakeRunner{}
	if err := f.runner(fr).proceed(); err != nil {
		t.Fatal(err)
	}
	f.check(t)
}

// Die Probe ändert nichts.
func TestEraseDryRunChangesNothing(t *testing.T) {
	f := newEraseFixture(t)
	before := treeSum(t, f.root)
	var out strings.Builder
	buildErasePlan(f.dir, f.spec).print(&out, f.spec)
	if treeSum(t, f.root) != before {
		t.Fatal("Probe hat etwas geändert")
	}
}

func treeSum(t *testing.T, root string) string {
	var b strings.Builder
	filepath.Walk(root, func(p string, fi os.FileInfo, err error) error {
		if err == nil {
			c, _ := os.ReadFile(p)
			fmt.Fprintf(&b, "%s %v %x\n", p, fi.Mode(), sha256.Sum256(c))
		}
		return nil
	})
	return b.String()
}

// Ohne Prüfsummenliste wüsste der Plan nicht, was zum Paket gehört: nichts wird gelöscht.
func TestEraseRefusesWithoutPackageList(t *testing.T) {
	f := newEraseFixture(t)
	os.Remove(filepath.Join(f.dir, manifestRel))
	if p := buildErasePlan(f.dir, f.spec); p.Problem == "" || len(p.Own) != 0 {
		t.Fatalf("Plan ohne Paketliste: %+v", p)
	}
	writeEraseMarker(f.dir, "files", 0)
	if err := f.runner(&fakeRunner{}).proceed(); err == nil {
		t.Fatal("ohne Paketliste gelöscht")
	}
	if _, err := os.Stat(filepath.Join(f.dir, "esphome.key")); err != nil {
		t.Fatal("ohne Paketliste gelöscht")
	}
}

// Absturzsicher: Merker zuerst, dann Dateien, dann WLAN und Neustart. Ein Stromausfall in jedem Schritt endet beim
// nächsten Start (-erase-resume) im selben Zustand.
func TestEraseResumesAfterPowerCut(t *testing.T) {
	f := newEraseFixture(t)
	f.spec.Network = []string{filepath.Join(t.TempDir(), "SetFacDefault")} // Herstellerprogramm (nicht in /data)
	os.WriteFile(f.spec.Network[0], []byte("#!/bin/sh\n"), 0o755)
	// 1. Strom weg mitten im Löschen: ein Teil ist schon weg, der Merker steht auf "files"
	writeEraseMarker(f.dir, "files", 0)
	os.Remove(filepath.Join(f.dir, "esphome.key"))
	os.RemoveAll(filepath.Join(f.root, "wifi"))
	// 2. Neustart: weiter ab "files"; das WLAN-Programm sieht den Merker "wifi 1" und startet (hier: nicht) neu
	var atNet string
	fr := &fakeRunner{onNet: func() { ph, n, _ := readEraseMarker(f.dir); atNet = fmt.Sprint(ph, " ", n) }}
	if err := f.runner(fr).proceed(); err != nil {
		t.Fatal(err)
	}
	f.check(t)
	if atNet != "wifi 1" {
		t.Fatalf("Merker beim WLAN-Programm: %q", atNet)
	}
	// das Programm kam zurück, ohne neu zu starten: gescheitert, eigener Neustart, beim nächsten Start Versuch 2
	if ph, n, _ := readEraseMarker(f.dir); ph != "wifi-failed" || n != 1 || fr.reboots != 1 {
		t.Fatalf("nach dem gescheiterten Versuch: %s %d, Neustarts %d", ph, n, fr.reboots)
	}
	fr2 := &fakeRunner{}
	f.runner(fr2).proceed()
	if ph, n, _ := readEraseMarker(f.dir); ph != "wifi-failed" || n != 2 || len(fr2.cmds) != 1 || fr2.reboots != 1 {
		t.Fatalf("Versuch 2: %s %d %v", ph, n, fr2.cmds)
	}
	// 3. Das Programm startete neu (Merker "wifi"): beim nächsten Start nur noch aufräumen
	writeEraseMarker(f.dir, "wifi", 2)
	fr3 := &fakeRunner{}
	f.runner(fr3).proceed()
	if _, _, ok := readEraseMarker(f.dir); ok || len(fr3.cmds) != 0 || fr3.reboots != 0 {
		t.Fatalf("nach dem Neustart: Merker %v, Programme %v, Neustarts %d", ok, fr3.cmds, fr3.reboots)
	}
	f.check(t)
	// 4. Ohne Merker: nichts
	fr4 := &fakeRunner{}
	f.runner(fr4).proceed()
	if len(fr4.cmds) != 0 || fr4.reboots != 0 {
		t.Fatal("ohne Merker etwas getan")
	}
}

// Nach drei gescheiterten Versuchen bleibt das WLAN, der Rest ist gelöscht, und der Lautsprecher läuft weiter.
func TestEraseGivesUpOnTheWiFiAfterThreeTries(t *testing.T) {
	f := newEraseFixture(t)
	f.spec.Network = []string{filepath.Join(t.TempDir(), "SetFacDefault")} // Herstellerprogramm (nicht in /data)
	os.WriteFile(f.spec.Network[0], []byte("#!/bin/sh\n"), 0o755)
	writeEraseMarker(f.dir, "wifi-failed", eraseNetTries)
	fr := &fakeRunner{}
	f.runner(fr).proceed()
	if _, _, ok := readEraseMarker(f.dir); ok || len(fr.cmds) != 0 || fr.reboots != 0 {
		t.Fatalf("nach %d Versuchen: Merker %v, %v", eraseNetTries, ok, fr.cmds)
	}
	b, _ := os.ReadFile(filepath.Join(f.dir, "hook.log"))
	if !strings.Contains(string(b), "Wi-Fi was KEPT") {
		t.Fatalf("hook.log: %s", b)
	}
	if r := readEraseResult(f.dir); r.Kind != resultWifiKept || !strings.Contains(r.Reason, "3 tries") {
		t.Fatalf("Ergebnis: %+v", r)
	}
}

// Die Vorgaben nach dem Löschen sind die der Vorlage device/afterparty/config.example.
func TestEraseConfigMatchesTemplate(t *testing.T) {
	fh, err := os.Open("../../device/afterparty/config.example")
	if err != nil {
		t.Fatal(err)
	}
	defer fh.Close()
	p := filepath.Join(t.TempDir(), "config")
	os.WriteFile(p, []byte(eraseConfig("k")), 0o600)
	got := &shellConfig{path: p}
	n := 0
	sc := bufio.NewScanner(fh)
	for sc.Scan() {
		k, v, ok := parseLine(sc.Text())
		if !ok {
			continue
		}
		n++
		if k == "UPDATE_PUBKEY" {
			v = "k"
		}
		if g := got.Get(k, "\x00fehlt"); g != v {
			t.Errorf("%s: %q statt %q", k, g, v)
		}
	}
	if n < 20 || len(got.lines()) != n+2 { // zwei Kommentarzeilen
		t.Fatalf("%d Werte in der Vorlage, %d Zeilen erzeugt", n, len(got.lines()))
	}
}

// -erase-now beendet Hook und Dienste und wartet auf ihr Ende (afterpartyd speichert dabei); ein Ende zählt nicht
// als Ausfall.
func TestEraseStopsServicesFirst(t *testing.T) {
	run := t.TempDir()
	cmd := exec.Command("sleep", "30")
	if err := cmd.Start(); err != nil {
		t.Skip(err)
	}
	done := make(chan struct{})
	go func() { cmd.Wait(); close(done) }()
	os.WriteFile(filepath.Join(run, "afterparty-svc-afterpartyd.pid"), []byte(fmt.Sprintln(cmd.Process.Pid)), 0o644)
	os.WriteFile(filepath.Join(run, "afterparty-hook.pid"), []byte(fmt.Sprintln(os.Getpid())), 0o644) // nie sich selbst
	r := &eraseRunner{run: run, sleep: time.Sleep, stopWait: 5 * time.Second, log: io.Discard}
	r.stopOthers()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Dienst läuft weiter")
	}
	if _, err := os.Stat(filepath.Join(run, "afterparty-svc-afterpartyd.expected")); err != nil {
		t.Fatal("Ende nicht angekündigt (zählte als Ausfall)")
	}
}
