package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Ablauf von "Alle Einstellungen löschen" (Plan: erase_plan.go). Absturzsicher über den Merker dataDir/erase-pending
// ("<Schritt> <Versuch>"), der vor allem anderen geschrieben wird:
//
//	files N      Dateien löschen und zurücksetzen (wiederholbar; N gescheiterte Versuche), danach "wifi 1"
//	wifi N       Versuch N des Herstellerprogramms läuft (es löscht WLAN und startet neu)
//	wifi-failed N  Versuch N kam zurück, startete nicht neu oder das WLAN steht noch da: beim Start Versuch N+1
//
// Ausgelöst (Taste, Weboberfläche) schreibt afterpartyd "files 0" und startet `afterpartyd -erase-now` abgetrennt; das
// beendet Watchdog (ordentlich), Hook und Dienste und arbeitet den Merker ab. Ein Stromausfall mittendrin: beim
// nächsten Start ruft der Hook vor allen Diensten `afterpartyd -erase-resume` auf, das dort weitermacht. Steht der
// Merker auf "wifi", kam ein Neustart; ob das WLAN wirklich weg ist, zeigen die Libre-Einstellungen selbst (NetCheck).
// Der Hook läuft erst wieder, wenn der Lautsprecher im WLAN ist; im Einrichtungsmodus bleibt der Merker bis dahin
// liegen (er schadet nicht).
//
// Das Ergebnis bleibt in dataDir/erase-result ("done", "wifi-kept" oder "incomplete", dann der Grund), bis zum
// nächsten Löschen oder bis der Besitzer es in der Weboberfläche zur Kenntnis nimmt. Nie "done", wenn etwas blieb.

const (
	eraseMarker      = "erase-pending"
	passwordOpenName = "password-open"
	eraseNetTries    = 3
	eraseFileTries   = 3
	eraseResultName  = "erase-result"
	eraseLogName     = "afterparty-erase.log"
)

func eraseMarkerPath(dir string) string { return filepath.Join(dir, eraseMarker) }

// readEraseMarker: Schritt und Versuch; ok=false ohne Merker.
func readEraseMarker(dir string) (phase string, n int, ok bool) {
	b, err := os.ReadFile(eraseMarkerPath(dir))
	if err != nil {
		return "", 0, false
	}
	f := strings.Fields(string(b))
	if len(f) == 0 {
		return "files", 0, true
	}
	if len(f) > 1 {
		n, _ = strconv.Atoi(f[1])
	}
	return f[0], n, true
}

// writeEraseMarker schreibt den Merker dauerhaft (Datei und Verzeichnis synchronisiert), bevor es weitergeht.
func writeEraseMarker(dir, phase string, n int) error {
	p := eraseMarkerPath(dir)
	tmp := p + ".new"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(f, "%s %d\n", phase, n)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, p)
	}
	if d, derr := os.Open(dir); derr == nil {
		d.Sync()
		d.Close()
	}
	return err
}

// Wie lange Programme des Herstellers laufen dürfen.
const (
	vendorLimit = 30 * time.Second
	netLimit    = 3 * time.Minute // löscht im NAND: nicht mittendrin abbrechen
)

// eraseRunner führt den Merker aus. Alles, was das Gerät berührt, ist austauschbar (Tests).
type eraseRunner struct {
	dir, run string
	spec     *eraseSpec
	exec     func(args []string, limit time.Duration) error // Programm starten und warten
	query    func(args []string) (string, error)            // Programm starten, Ausgabe lesen
	remove   func(path string) error                        // löschen (os.RemoveAll)
	reboot   func() error
	sleep    func(time.Duration)
	netWait  time.Duration // so lange auf den Neustart durch das Herstellerprogramm warten
	stopWait time.Duration // so lange auf das Ende jedes beendeten Prozesses warten
	log      io.Writer
}

func newEraseRunner() *eraseRunner {
	return &eraseRunner{dir: dataDir, run: runDir, spec: hw.Erase, exec: runTimed, query: runOutput, remove: os.RemoveAll, reboot: rebootNow, sleep: time.Sleep,
		netWait: time.Minute, stopWait: 10 * time.Second, log: os.Stderr}
}

func (r *eraseRunner) logf(format string, args ...any) {
	fmt.Fprintf(r.log, "%s %s: %s\n", time.Now().Format("2006-01-02 15:04:05"), eraseLabelEn, fmt.Sprintf(format, englishArgs(args)...))
}

// note: eine Zeile in hook.log (nach dem Löschen die erste der neuen Datei).
func (r *eraseRunner) note(msg string) {
	r.logf("%s", msg)
	f, err := os.OpenFile(filepath.Join(r.dir, "hook.log"), os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
	if err != nil {
		return
	}
	fmt.Fprintf(f, "%s %s: %s\n", time.Now().Format("2006-01-02 15:04:05"), eraseLabelEn, msg)
	f.Close()
}

// proceed arbeitet den Merker ab; ohne Merker nichts.
func (r *eraseRunner) proceed() error {
	phase, n, ok := readEraseMarker(r.dir)
	switch {
	case !ok:
		return nil
	case phase == "wifi":
		return r.afterNetwork(n)
	case phase == "wifi-failed" && n >= eraseNetTries:
		r.finish(resultWifiKept, fmt.Sprintf("the vendor program did not erase the Wi-Fi in %d tries", n))
		return nil
	case phase == "wifi-failed":
		return r.network(n + 1)
	}
	return r.filesStep(n)
}

// filesStep: ein Versuch des Löschens. Bleibt etwas, versucht es der nächste Start wieder (eraseFileTries); danach
// "incomplete" und kein Löschen des WLANs, damit der Lautsprecher erreichbar bleibt und es zeigen kann.
func (r *eraseRunner) filesStep(n int) error {
	err := r.files()
	switch {
	case err == nil:
		return r.network(1)
	case errors.Is(err, errEraseRefused):
		return err
	}
	n++
	if n >= eraseFileTries {
		r.finish(resultIncomplete, fmt.Sprintf("%d tries could not remove everything (%v); the Wi-Fi was left as it was", n, err))
		return r.reboot()
	}
	if werr := writeEraseMarker(r.dir, "files", n); werr != nil {
		return werr
	}
	r.note(fmt.Sprintf("not everything could be removed (%v); trying again after the restart (%d of %d)", err, n+1, eraseFileTries))
	return r.reboot()
}

var errEraseRefused = errors.New("refused")

// afterNetwork: nach dem Neustart durch das Herstellerprogramm, Einstellung für Einstellung (NetKeys). Leer: weg. Wert
// mit demselben Fingerabdruck wie vor dem ersten Versuch: alt, also nicht gelöscht. Anderer Wert: neu eingerichtet
// (der Hook läuft erst wieder, wenn der Lautsprecher im WLAN ist, und das kann schon das neue sein). Ein neuer Versuch
// nur, wenn Altes da ist und nichts Neues; Neues wird nie gelöscht. Fertig ("done") nur, wenn nichts Altes blieb.
func (r *eraseRunner) afterNetwork(n int) error {
	if r.spec == nil || len(r.spec.NetCheck) == 0 {
		r.finish(resultDone, "")
		return nil
	}
	now, err := r.netValues()
	if err != nil {
		r.finish(resultWifiKept, "could not confirm that the Wi-Fi was erased ("+err.Error()+")")
		return nil
	}
	before, salt := r.netBefore()
	var old, unknown []string
	fresh := false
	for _, k := range r.spec.NetKeys {
		v := now[k]
		switch {
		case v == "":
		case before == nil:
			unknown = append(unknown, k)
		case netPrint(salt, k, v) == before[k]:
			old = append(old, k)
		default:
			fresh = true
		}
	}
	switch {
	case len(unknown) > 0:
		r.finish(resultWifiKept, "could not confirm that the Wi-Fi was erased (its settings could not be read before)")
	case len(old) > 0 && !fresh && n < eraseNetTries:
		r.logf("Wi-Fi not erased (try %d): still the old %s", n, strings.Join(old, ", "))
		if werr := writeEraseMarker(r.dir, "wifi-failed", n); werr != nil {
			return werr
		}
		return r.network(n + 1)
	case len(old) > 0:
		r.finish(resultWifiKept, "the vendor settings "+strings.Join(old, ", ")+" still hold the old Wi-Fi")
	default:
		r.finish(resultDone, "")
	}
	return nil
}

const eraseNetBeforeName = "erase-wifi-before"

// netValues: die WLAN-Einstellungen NetKeys (nur im Speicher; abgelegt werden nur Fingerabdrücke).
func (r *eraseRunner) netValues() (map[string]string, error) {
	vals := map[string]string{}
	if r.spec == nil || len(r.spec.NetCheck) == 0 {
		return vals, nil
	}
	for _, k := range r.spec.NetKeys {
		out, err := r.query(append(append([]string(nil), r.spec.NetCheck...), k))
		v, known := libreValue(out, k)
		if !known {
			return nil, fmt.Errorf("could not read the vendor setting %s: %v", k, err)
		}
		vals[k] = v
	}
	return vals, nil
}

// netPrint: Fingerabdruck eines Werts (gesalzen, je Name); "" für einen leeren.
func netPrint(salt, key, v string) string {
	if v == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(salt + "\x00" + key + "\x00" + v))
	return hex.EncodeToString(sum[:])
}

// netBefore: Fingerabdrücke vor dem ersten Versuch je Name und das Salz (nil: unbekannt). Datei: erste Zeile das
// Salz, dann "<Name> <Fingerabdruck>" ("-" für leer).
func (r *eraseRunner) netBefore() (map[string]string, string) {
	b, err := os.ReadFile(filepath.Join(r.dir, eraseNetBeforeName))
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if err != nil || len(lines) < 2 {
		return nil, ""
	}
	m := map[string]string{}
	for _, l := range lines[1:] {
		if k, fp, ok := strings.Cut(l, " "); ok {
			m[k] = strings.TrimPrefix(fp, "-")
		}
	}
	return m, lines[0]
}

// rememberNet: vor dem ersten Versuch die Fingerabdrücke ablegen (nur root lesbar, nach dem Ende gelöscht).
func (r *eraseRunner) rememberNet() {
	p := filepath.Join(r.dir, eraseNetBeforeName)
	if _, err := os.Stat(p); err == nil {
		return
	}
	vals, err := r.netValues()
	if err != nil {
		r.logf("Wi-Fi settings not readable before the erase: %v", err)
		return
	}
	salt := randomHex(16)
	var b strings.Builder
	b.WriteString(salt + "\n")
	for _, k := range r.spec.NetKeys {
		fp := netPrint(salt, k, vals[k])
		if fp == "" {
			fp = "-"
		}
		fmt.Fprintf(&b, "%s %s\n", k, fp)
	}
	writePrivate(p, []byte(b.String()))
}

func randomHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// libreValue liest die Ausgabe von "getenv <Name>" (testenv): Wert, und ob die Ausgabe verstanden wurde.
func libreValue(out, key string) (string, bool) {
	for _, l := range strings.Split(out, "\n") {
		l = strings.TrimSpace(l)
		if v, ok := strings.CutPrefix(l, "ENV: Value found "+key+" :"); ok {
			return strings.TrimSpace(v), true
		}
		if l == "ENV: ERROR "+key+" not found" {
			return "", true
		}
	}
	return "", false
}

// files: der wiederholbare Teil. Gelöscht wird nach dem Plan, der beim Auslösen geprüft wurde.
func (r *eraseRunner) files() error {
	if r.spec != nil {
		for _, c := range r.spec.Feedback {
			r.exec(c, vendorLimit)
		}
		for _, c := range r.spec.Stop {
			if err := r.exec(c, vendorLimit); err != nil {
				r.logf("%s: %v", strings.Join(c, " "), err)
			}
		}
	}
	p := buildErasePlan(r.dir, r.spec)
	if p.Problem != "" {
		r.note("not done: " + p.Problem)
		os.Remove(eraseMarkerPath(r.dir))
		return fmt.Errorf("%w: %s", errEraseRefused, p.Problem)
	}
	// zuerst der Merker für das erste Passwort: ohne ihn erzeugte afterpartyd ein Passwort, das niemand kennt
	if err := writePrivate(filepath.Join(r.dir, passwordOpenName), nil); err != nil {
		return err
	}
	failed := r.apply(p)
	for _, e := range p.Errors {
		r.logf("cannot read %s", e)
	}
	failed += len(p.Errors)
	syscall.Sync()
	if failed > 0 {
		return fmt.Errorf("%d entries could not be removed, see %s", failed, eraseLogName)
	}
	r.note("settings erased")
	return nil
}

// apply: erst löschen (macht Platz), dann zurücksetzen; Fehler einzelner Einträge halten nichts auf.
func (r *eraseRunner) apply(p erasePlan) (failed int) {
	for _, pass := range []eraseAct{actDelete, actReset} {
		for _, e := range p.Own {
			if e.Act != pass {
				continue
			}
			if err := r.applyOwn(e); err != nil {
				failed++
				r.logf("%s: %v", e.Path, err)
			}
		}
		if pass == actDelete {
			failed += r.applyVendor(p)
		}
	}
	return failed
}

func (r *eraseRunner) applyVendor(p erasePlan) (failed int) {
	for _, e := range p.Others {
		if e.Act != actDelete {
			continue
		}
		if err := r.remove(filepath.Join(p.Vendor, strings.TrimSuffix(e.Path, "/"))); err != nil {
			failed++
			r.logf("%s: %v", e.Path, err)
		}
	}
	return failed
}

func (r *eraseRunner) applyOwn(e eraseEntry) error {
	full := filepath.Join(r.dir, strings.TrimSuffix(strings.TrimSuffix(e.Path, "*"), "/"))
	switch {
	case e.Act == actReset:
		return r.reset(e.Path)
	case e.Act == actDelete && strings.HasSuffix(e.Path, "/*"):
		return r.removeChildren(full)
	case e.Act == actDelete:
		return r.remove(full)
	}
	return nil
}

func (r *eraseRunner) removeChildren(dir string) error {
	ents, err := eraseReadDir(dir)
	if err != nil {
		return err
	}
	var first error
	for _, e := range ents {
		if err := r.remove(filepath.Join(dir, e.Name())); err != nil && first == nil {
			first = err
		}
	}
	return first
}

func (r *eraseRunner) reset(rel string) error {
	p := filepath.Join(r.dir, rel)
	switch rel {
	case "config":
		old := &shellConfig{path: p}
		return writePrivate(p, []byte(eraseConfig(old.Get("UPDATE_PUBKEY", ""))))
	case "authorized_keys":
		return writePrivate(p, nil)
	case "bluez/etc/bluetooth/main.conf":
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		out := regexp.MustCompile(`(?m)^Name = .*$`).ReplaceAll(b, []byte("Name = "+hw.DefaultName))
		tmp := p + ".new"
		if err := os.WriteFile(tmp, out, 0o644); err != nil {
			return err
		}
		return os.Rename(tmp, p)
	}
	return fmt.Errorf("no reset for %s", rel)
}

// eraseConfigDefaults: die Werte aus device/afterparty/config.example (TestEraseConfigMatchesTemplate prüft das).
// TARGET und DEVICE_NAME kommen vom Zielgerät, UPDATE_PUBKEY bleibt.
var eraseConfigDefaults = [][2]string{
	{"SENDSPIN_SERVER", ""}, {"DHCP_HOSTNAME", "invoke"}, {"BLUETOOTH_PAIRING", "button"}, {"TIMEZONE", "UTC"},
	{"SERVICE_SPOTIFY", "off"}, {"SERVICE_UPNP", "off"}, {"SERVICE_CAST", "off"}, {"SERVICE_AIRPLAY", "on"},
	{"SERVICE_SENDSPIN", "on"}, {"SERVICE_BLUETOOTH", "on"}, {"SERVICE_TIDAL", "on"}, {"SERVICE_SNAPCAST", "off"},
	{"AIRPLAY_PASSWORD", ""}, {"SNAPCAST_SERVER", ""}, {"NTP_SERVER", "pool.ntp.org"}, {"WEB_TLS", "off"}, {"WEB_UI", ""},
	{"HOME_ASSISTANT", ""}, {"SSH", "off"},
	{"UPDATE_CHECK", ""}, {"WATCHDOG", "on"}, {"HARDEN_SYSCTL", ""}, {"FIREWALL_FROM", ""}, {"DNSMASQ_USER", ""},
	{"CAST_PLAYER_UID", ""}, {"MEDIA_UID", ""}, {"SENDSPIN_UID", ""}, {"UPNP_UID", ""}, {"SPOTIFY_UID", ""}, {"AIRPLAY_UID", ""},
	{"SNAPCAST_UID", ""},
}

func eraseConfig(pubkey string) string {
	var b strings.Builder
	b.WriteString("# Konfiguration von Afterparty (sh-Syntax), nach \"" + eraseLabelDe + "\" auf den Vorgaben.\n")
	b.WriteString("# Beschreibung aller Werte: device/afterparty/config.example im Quellcode.\n")
	fmt.Fprintf(&b, "TARGET=%s\nDEVICE_NAME=%s\n", shellQuote(hw.ID), shellQuote(hw.DefaultName))
	for _, kv := range eraseConfigDefaults {
		fmt.Fprintf(&b, "%s=%s\n", kv[0], shellQuote(kv[1]))
	}
	fmt.Fprintf(&b, "UPDATE_PUBKEY=%s\n", shellQuote(pubkey))
	return b.String()
}

// network: WLAN löschen und neu starten (Herstellerprogramm). Kommt es zurück oder startet das Gerät nicht binnen
// netWait neu, zählt der Versuch als gescheitert und das Gerät startet selbst neu (der nächste Start versucht es wieder).
func (r *eraseRunner) network(n int) error {
	if r.spec == nil || len(r.spec.Network) == 0 || !programExists(r.spec.Network[0]) {
		r.finish(resultWifiKept, "there is no vendor program for the Wi-Fi on this device")
		return r.reboot()
	}
	r.rememberNet()
	if err := writeEraseMarker(r.dir, "wifi", n); err != nil {
		return err
	}
	r.logf("erasing the Wi-Fi and restarting (%s, try %d)", strings.Join(r.spec.Network, " "), n)
	err := r.exec(r.spec.Network, netLimit)
	if err == nil {
		r.sleep(r.netWait)
		err = errors.New("no restart")
	}
	r.logf("Wi-Fi not erased (try %d): %v", n, err)
	if werr := writeEraseMarker(r.dir, "wifi-failed", n); werr != nil {
		return werr
	}
	return r.reboot()
}

const (
	resultDone       = "done"
	resultWifiKept   = "wifi-kept"
	resultIncomplete = "incomplete"
)

// finish: Ergebnis dauerhaft ablegen, dann den Merker entfernen (dazwischen ein Stromausfall: es endet noch einmal).
func (r *eraseRunner) finish(kind, reason string) {
	if err := writePrivate(filepath.Join(r.dir, eraseResultName), []byte(kind+"\n"+reason+"\n")); err != nil {
		r.logf("result not saved: %v", err)
	}
	syscall.Sync()
	os.Remove(eraseMarkerPath(r.dir))
	os.Remove(filepath.Join(r.dir, eraseNetBeforeName))
	switch kind {
	case resultDone:
		r.note("done: set up the speaker again (Wi-Fi, web password, Home Assistant)")
	case resultWifiKept:
		r.note("done, but the Wi-Fi was KEPT: " + reason + ". The speaker stays on its network. Open the web page to set a new password.")
	default:
		r.note("NOT COMPLETE: " + reason + ". Some settings may still be on the speaker; see " + eraseLogName + " and try again from the web page.")
	}
	syscall.Sync()
}

// eraseResult: Ergebnis des letzten Löschens (Kind "" = keines oder zur Kenntnis genommen).
type eraseResult struct {
	Kind   string `json:"result,omitempty"`
	Reason string `json:"reason,omitempty"`
}

func readEraseResult(dir string) eraseResult {
	b, err := os.ReadFile(filepath.Join(dir, eraseResultName))
	if err != nil {
		return eraseResult{}
	}
	kind, reason, _ := strings.Cut(string(b), "\n")
	return eraseResult{Kind: strings.TrimSpace(kind), Reason: strings.TrimSpace(reason)}
}

// stopOthers (nur -erase-now): Watchdog ordentlich schließen (kein Neustart mitten im Löschen), dann Hook und
// Dienste beenden und auf ihr Ende warten; afterpartyd schreibt beim Beenden seine Einstellungen, erst danach wird
// gelöscht. Wie stop_all in apply-update.sh; .expected, damit kein Ende als Ausfall zählt.
func (r *eraseRunner) stopOthers() {
	r.stopPID(filepath.Join(r.run, "afterparty-watchdog.pid"))
	r.stopPID(filepath.Join(r.run, "afterparty-hook.pid"))
	r.stopPID(filepath.Join(r.run, "afterparty-keeper.pid")) // ends with the hook; it must not start the services again
	pfs, _ := filepath.Glob(filepath.Join(r.run, "afterparty-svc-*.pid"))
	for _, pf := range pfs {
		os.WriteFile(strings.TrimSuffix(pf, ".pid")+".expected", nil, 0o644)
		r.stopPID(pf)
	}
}

func (r *eraseRunner) stopPID(pf string) {
	b, err := os.ReadFile(pf)
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || pid <= 1 || pid == os.Getpid() {
		return
	}
	if syscall.Kill(pid, syscall.SIGTERM) != nil {
		return
	}
	for t := time.Duration(0); t < r.stopWait; t += 200 * time.Millisecond {
		if syscall.Kill(pid, 0) != nil {
			return
		}
		r.sleep(200 * time.Millisecond)
	}
	syscall.Kill(pid, syscall.SIGKILL)
}

func runTimed(args []string, limit time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	return exec.CommandContext(ctx, args[0], args[1:]...).Run()
}

func runOutput(args []string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, args[0], args[1:]...).CombinedOutput()
	return string(out), err
}

func rebootNow() error {
	syscall.Sync()
	// mit Pfad: das /sbin/reboot der Invoke (busybox) meldet Erfolg und tut nichts
	if err := exec.Command("/bin/reboot").Run(); err == nil {
		time.Sleep(time.Minute)
	}
	return syscall.Reboot(syscall.LINUX_REBOOT_CMD_RESTART)
}

// ---- Auslösen ----

// eraseRefusal: Gründe, nicht zu beginnen.
func eraseRefusal() error {
	if _, _, ok := readEraseMarker(dataDir); ok {
		return uiErrorf(eraseLabelEn+" is already running", eraseLabelDe+" läuft schon")
	}
	if _, err := os.Stat(filepath.Join(dataDir, "update-applying")); err == nil || updateLockHolder() != 0 {
		return errUpdateRunning()
	}
	if p := buildErasePlan(dataDir, hw.Erase); p.Problem != "" {
		return uiErrorf(eraseLabelEn+": %s", eraseLabelDe+": %s", p.Problem)
	}
	return nil
}

// eraseSpawn startet den abgetrennten Lauf (Tests ersetzen es).
var eraseSpawn = func() error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	lf, err := os.OpenFile(filepath.Join(runDir, eraseLogName), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer lf.Close()
	cmd := exec.Command(self, "-erase-now")
	cmd.Stdout, cmd.Stderr = lf, lf
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// startErase: Merker schreiben, Lauf starten. source: "button" oder "web" (Protokoll).
func (a *app) startErase(source string) error {
	if err := eraseRefusal(); err != nil {
		return err
	}
	if err := writeEraseMarker(dataDir, "files", 0); err != nil {
		return err
	}
	if err := eraseSpawn(); err != nil {
		os.Remove(eraseMarkerPath(dataDir))
		return err
	}
	logf("%s: started (%s); the speaker restarts in setup mode", eraseLabelEn, source)
	return nil
}

// eraseCommand: afterpartyd -erase-dry-run | -erase-now | -erase-resume (main.go, helperCall).
func eraseCommand(mode string, out io.Writer) int {
	selectTarget(envOr("AFTERPARTY_TARGET", (&shellConfig{path: filepath.Join(dataDir, "config")}).Get("TARGET", defaultTarget)))
	if mode == "-erase-dry-run" {
		buildErasePlan(dataDir, hw.Erase).print(out, hw.Erase)
		return 0
	}
	r := newEraseRunner()
	if _, _, ok := readEraseMarker(r.dir); !ok {
		return 0
	}
	if !r.lock(mode == "-erase-resume") {
		r.logf("an update holds the lock, not started")
		os.Remove(eraseMarkerPath(r.dir))
		return 1
	}
	defer releaseUpdateLock()
	if mode == "-erase-now" {
		r.stopOthers()
	}
	if err := r.proceed(); err != nil {
		r.logf("%v", err)
		return 1
	}
	return 0
}

// lock: die Update-Sperre (kein Update und keine Rücknahme gleichzeitig). wait (beim Start): eine eben begonnene
// Rücknahme erst zu Ende kommen lassen, höchstens 10 Minuten; danach trotzdem (das Paket bleibt ohnehin unberührt).
func (r *eraseRunner) lock(wait bool) bool {
	for t := time.Duration(0); ; t += 2 * time.Second {
		_, applying := os.Stat(filepath.Join(r.dir, "update-applying"))
		if applying != nil && acquireUpdateLock() == nil {
			return true
		}
		if !wait {
			return false
		}
		if t >= 10*time.Minute {
			r.logf("an update still holds the lock after 10 minutes, going on without it")
			return true
		}
		r.sleep(2 * time.Second)
	}
}
