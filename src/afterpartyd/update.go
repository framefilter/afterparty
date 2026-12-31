package main

import (
	"archive/tar"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"relsign/release"
)

// Updates aus der Oberfläche: Die Release-Seite (GitHub) bietet je Version ein Paket afterparty-<Version>-<Paket>.tar.gz (Paket je Zielgerät; einziges ist invoke)
// (Aufbau wie /data/afterparty) und eine Signatur .sig an. afterpartyd lädt beides, prüft die Ed25519-Signatur gegen den
// Schlüssel UPDATE_PUBKEY aus der Shell-Konfiguration (ohne Schlüssel kein Update aus der Oberfläche), packt nach
// /data/afterparty/.stage-web aus (nur Programme, Dienste und Systemdateien, nie Einstellungen oder Schlüssel) und übergibt an
// apply-update.sh: das sichert den alten Stand, setzt den neuen in Kraft, startet die Dienste neu und nimmt das Update
// zurück, wenn danach ein Dienst wiederholt ausfällt. Signiert wird mit tools/make-release.sh (src/relsign).
//
// Signatur (.sig, Format in src/relsign/release): Ed25519 über Version, Zielgerät und SHA-256 des Pakets gemeinsam.
// Angenommen wird nur ein Paket für dieses Gerät (hw.Package) mit höherer Version als der laufenden: kein Downgrade
// durch ein älteres, gültig signiertes Paket. Zurück geht es nur über "Zurücknehmen" (Anmeldung im Browser).

type UpdateSettings struct {
	URL string `json:"url"` // Release-API (GitHub .../releases/latest) oder Spiegel-Verzeichnis (.../); leer = Standard
	// Kanal-Manifeste (update_channel.go): stable oder beta, leer = nach der laufenden Version (channel); automatisch installieren nachts (update_auto.go)
	Channel    string `json:"channel"`
	Auto       bool   `json:"auto"`
	AutoWindow string `json:"autoWindow"` // "02:00-05:00" (leer); Ortszeit des Lautsprechers
}

const defaultUpdateURL = "https://api.github.com/repos/framefilter/afterparty/releases/latest"

type updateInfo struct {
	Current   string `json:"current"`
	Latest    string `json:"latest"`
	Name      string `json:"name"`
	Notes     string `json:"notes"`
	Available bool   `json:"available"`
	// KeyMismatch: eine neuere Version ist da, ihre Pakete sind aber nicht mit UPDATE_PUBKEY signiert (z. B. das
	// Originalprojekt auf einem Gerät mit dem Schlüssel eines Forks); sie wird nicht angeboten.
	KeyMismatch bool `json:"keyMismatch"`
	// CheckOff: UPDATE_CHECK="off", die Release-Seite wird nicht gefragt (Updates mit install.sh, rollout.sh oder
	// hochgeladenem Paket)
	CheckOff   bool   `json:"checkOff"`
	KeySet     bool   `json:"keySet"`
	Busy       bool   `json:"busy"`
	Message    string `json:"message"`
	MessageEn  string `json:"messageEn"`
	Pending    bool   `json:"pending"`    // läuft gerade die Beobachtung nach einem Update
	RolledBack string `json:"rolledBack"` // Grund des letzten Rückfalls ("" = keiner)
	Channel    string `json:"channel"`    // Kanal des Manifests ("" = alte Release-API)
	Status     string `json:"status"`     // letztes Ergebnis (update_auto.go), wie update_status in Home Assistant
	ReleaseURL string `json:"releaseUrl"`
	asset      string
	sig        string
	sha        string // SHA-256 laut Manifest ("" = alte Release-API)
}

var upd struct {
	mu   sync.Mutex
	busy bool
	auto bool // nächtliche Installation (update_night.go): nichts, was die Hersteller-Software neu startet
	msg  string
	en   string // msg auf Englisch
}

func currentVersion() string {
	if b, err := os.ReadFile(filepath.Join(dataDir, "VERSION")); err == nil {
		if v := strings.TrimSpace(string(b)); v != "" {
			return v
		}
	}
	return version
}

// verifyPackage prüft die Signatur (sig: Inhalt der .sig-Datei) mit dem Schlüssel (Base64, 32 Byte), die Prüfsumme des
// Pakets, das Zielgerät und dass die Version höher ist als current.
func verifyPackage(pkg io.Reader, sig []byte, pubkey, current, target string) (release.Manifest, error) {
	m, err := checkSignature(sig, pubkey, current, target)
	if err != nil {
		return m, err
	}
	sum, err := release.Digest(pkg)
	if err != nil {
		return m, err
	}
	if sum != m.SHA256 {
		return m, uiErrorf("signature does not match: package modified", "Signatur passt nicht: Paket verändert")
	}
	return m, nil
}

// checkSignature: alles, was sich ohne das Paket prüfen lässt (Schlüssel, Signatur, Zielgerät, neuere Version); vor
// dem Download oder Kopieren, damit ein fremdes Paket keinen Platz auf /data belegt.
func checkSignature(sig []byte, pubkey, current, target string) (release.Manifest, error) {
	pk, err := base64.StdEncoding.DecodeString(strings.TrimSpace(pubkey))
	if err != nil || len(pk) != ed25519.PublicKeySize {
		return release.Manifest{}, uiErrorf("UPDATE_PUBKEY is not an Ed25519 key", "UPDATE_PUBKEY ist kein Ed25519-Schlüssel")
	}
	m, err := release.Verify(sig, pk)
	if err != nil {
		return m, uiErrorf("package not signed with this speaker's update key (UPDATE_PUBKEY), or signature damaged",
			"Paket nicht mit dem Update-Schlüssel dieses Lautsprechers (UPDATE_PUBKEY) signiert oder Signatur beschädigt")
	}
	if m.Target != target {
		return m, uiErrorf("package for %s, this device needs %s", "Paket für %s, dieses Gerät braucht %s", m.Target, target)
	}
	if newer, err := isNewer(m.Version, current); err != nil || !newer {
		return m, uiErrorf("version %s is not newer than %s (no downgrade)%s", "Version %s ist nicht neuer als %s (kein Downgrade)%s", m.Version, current, errSuffix(err))
	}
	return m, nil
}

// isNewer: Version v ist höher als current.
func isNewer(v, current string) (bool, error) {
	c, err := release.Compare(v, current)
	return c > 0, err
}

func errSuffix(err error) string {
	if err == nil {
		return ""
	}
	return ": " + err.Error()
}

// allowedUpdatePath: welche Dateien ein Update ersetzen darf.
func allowedUpdatePath(p string) bool {
	p = path.Clean(strings.TrimPrefix(p, "./"))
	if p == "." || strings.HasPrefix(p, "../") || strings.HasPrefix(p, "/") || strings.Contains(p, "/../") {
		return false
	}
	switch p {
	case "boot.sh", "hook.sh", "apply-update.sh", "asound-music.conf", "ca-certificates.crt",
		"dropbearmulti", "VERSION", ".remove", "target.sh", "migrate.sh", "dbus-system.conf":
		return true
	}
	if slices.Contains(hw.UpdateFiles, p) {
		return true
	}
	for _, pre := range []string{"bin/", "lib/", "services/", "bluez/bin/", "bluez/lib/", "bluez/libexec/", "share/wake/"} {
		if strings.HasPrefix(p, pre) {
			return true
		}
	}
	return false
}

const removeListName = ".remove"

// removablePath: was .remove nennen darf: was ein Update ersetzen darf, dazu alte Tidal-Bibliotheken und dbus-Konfiguration.
func removablePath(p string) bool {
	if allowedUpdatePath(p) {
		return true
	}
	p = path.Clean(strings.TrimPrefix(p, "./"))
	return p == "tidal/dbus-system.conf" || strings.HasPrefix(p, "tidal/lib/")
}

// checkRemoveList: .remove darf nur removablePath nennen (nie Einstellungen oder Schlüssel).
func checkRemoveList(file string) error {
	b, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	for _, line := range strings.Split(string(b), "\n") {
		if line != "" && !removablePath(line) {
			return uiErrorf("%s contains forbidden path %s", "%s enthält unzulässigen Pfad %s", removeListName, line)
		}
	}
	return nil
}

// stageChanged packt das Paket aus r nach stage aus, aber nur Dateien, deren Inhalt sich von denen unter installed
// unterscheidet (VERSION und .remove immer; nur erlaubte Pfade, nur Dateien und Verzeichnisse). Platz wird je Datei
// geprüft, bevor sie geschrieben wird. Liest r bis zum Ende (die Prüfsumme des Aufrufers deckt so das ganze Paket ab).
func stageChanged(r io.Reader, stage, installed string) (int, error) {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return 0, err
	}
	tr := tar.NewReader(gz)
	n := 0
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return n, err
		}
		changed, err := stageEntry(tr, h, stage, installed)
		if err != nil {
			return n, err
		}
		updateEntryRead()
		if changed {
			n++
		}
	}
	if _, err := io.Copy(io.Discard, gz); err != nil { // Rest des Archivs und gzip-Prüfsumme
		return n, err
	}
	if _, err := io.Copy(io.Discard, io.LimitReader(r, maxUpdatePkg)); err != nil {
		return n, err
	}
	if _, err := os.Stat(filepath.Join(stage, "VERSION")); err != nil {
		return n, uiErrorf("package has no VERSION", "Paket ohne VERSION")
	}
	return n, nil
}

// stageEntry: einen Eintrag nach stage, wenn er sich vom installierten unterscheidet (true = geschrieben).
func stageEntry(tr io.Reader, h *tar.Header, stage, installed string) (bool, error) {
	switch {
	case h.Typeflag == tar.TypeDir:
		return false, nil
	case h.Typeflag != tar.TypeReg:
		return false, uiErrorf("unexpected entry %s", "unerwarteter Eintrag %s", h.Name)
	case !allowedUpdatePath(h.Name):
		return false, uiErrorf("package contains forbidden file %s", "Paket enthält unzulässige Datei %s", h.Name)
	}
	name := updateName(h.Name)
	dst := filepath.Join(stage, name)
	cmp := filepath.Join(installed, name)
	if name == "VERSION" || name == removeListName {
		cmp = ""
	}
	changed, err := copyIfDifferent(dst, io.LimitReader(tr, maxUpdatePkg), h.Size, cmp)
	if err != nil || !changed {
		return false, err
	}
	os.Chmod(dst, os.FileMode(h.Mode)&0o755|0o600)
	if name == removeListName {
		return true, checkRemoveList(dst)
	}
	return true, nil
}

func updateURL(a *app) string {
	if u := a.st.Snapshot().Update.URL; u != "" {
		return u
	}
	return defaultUpdateURL
}

var httpClient = &http.Client{Timeout: 10 * time.Minute}

// checkUpdate fragt die Release-Seite nach der neuesten Version.
func (a *app) checkUpdate() (updateInfo, error) {
	info := a.updateStatus()
	if info.CheckOff {
		return info, nil
	}
	if u, ok := manifestURL(updateURL(a), a.channel()); ok {
		info, missing, err := a.checkManifest(info, u)
		// no way around the signed manifest: without it, whoever holds the GitHub account could offer anything
		if missing && a.channel() == "stable" && updateURL(a) == defaultUpdateURL {
			err = errNoRelease
		}
		return info, err
	}
	return a.checkReleaseAPI(info)
}

// errNoRelease: nothing finished is published; that is not a failed check.
var errNoRelease = uiErrorf(`no finished release found (test versions: update channel "beta")`,
	`keine fertige Version gefunden (Testfassungen: Kanal „beta“)`)

// checkReleaseAPI: alte Release-API (GitHub-Format), nur für eigene Release-Adressen.
func (a *app) checkReleaseAPI(info updateInfo) (updateInfo, error) {
	req, err := http.NewRequest("GET", updateURL(a), nil)
	if err != nil { // an address saved before check() looked at the whole of it
		return info, uiErrorf("release address not valid: %v", "Release-Adresse ungültig: %v", err)
	}
	req.Header.Set("Accept", "application/json")
	c := &http.Client{Timeout: 20 * time.Second}
	res, err := c.Do(req)
	if err != nil {
		return info, uiErrorf("release page not reachable: %v", "Release-Seite nicht erreichbar: %v", err)
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return info, errNoRelease // GitHub's answer while there are only test versions
	}
	if res.StatusCode != 200 {
		return info, uiErrorf("release page: %s", "Release-Seite: %s", res.Status)
	}
	var rel struct {
		Tag    string `json:"tag_name"`
		Name   string `json:"name"`
		Body   string `json:"body"`
		Assets []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&rel); err != nil {
		return info, err
	}
	info.Latest, info.Name, info.Notes = rel.Tag, rel.Name, rel.Body
	for _, as := range rel.Assets {
		switch {
		case strings.HasSuffix(as.Name, "-"+hw.Package+".tar.gz"):
			info.asset = as.URL
		case strings.HasSuffix(as.Name, "-"+hw.Package+".tar.gz.sig"):
			info.sig = as.URL
		}
	}
	newer, _ := isNewer(rel.Tag, info.Current)
	info.Available = newer && info.asset != "" && info.sig != ""
	if info.Available && a.otherKey(info.sig) {
		info.Available, info.KeyMismatch = false, true
	}
	return info, nil
}

// otherKey: die Signatur unter url ist gültig formatiert, aber nicht mit UPDATE_PUBKEY gemacht. Nicht erreichbar oder
// kein Schlüssel gesetzt: false (die Installation prüft ohnehin).
func (a *app) otherKey(url string) bool {
	pk, err := base64.StdEncoding.DecodeString(strings.TrimSpace(a.cfg.Get("UPDATE_PUBKEY", "")))
	if err != nil || len(pk) != ed25519.PublicKeySize {
		return false
	}
	sig, err := fetchSig(url)
	if err != nil {
		return false
	}
	_, err = release.Verify(sig, pk)
	return err != nil
}

// updateCheckOff: only UPDATE_CHECK="off" stops the search for new versions. Empty (the default) searches, so that Home
// Assistant offers updates as for any ESPHome device.
func updateCheckOff(c *shellConfig) bool { return strings.EqualFold(c.Get("UPDATE_CHECK", ""), "off") }

// errCheckOff: Release-Prüfung abgeschaltet (UPDATE_CHECK="off").
func errCheckOff() error {
	return uiErrorf("the release check is off on this speaker (UPDATE_CHECK): update with install.sh or upload a signed package",
		"die Release-Prüfung ist auf diesem Lautsprecher aus (UPDATE_CHECK): mit install.sh aktualisieren oder ein signiertes Paket hochladen")
}

// updateAvailable: neueste Version, wenn sie sich hier installieren lässt; sonst der Grund.
func (a *app) updateAvailable() (updateInfo, error) {
	info, err := a.checkUpdate()
	switch {
	case err != nil:
		return info, err
	case info.CheckOff:
		return info, errCheckOff()
	case info.KeyMismatch:
		return info, uiErrorf("version %s is published, but its packages are not signed with this speaker's update key (UPDATE_PUBKEY)",
			"Version %s ist erschienen, ihre Pakete sind aber nicht mit dem Update-Schlüssel dieses Lautsprechers (UPDATE_PUBKEY) signiert",
			info.Latest)
	case !info.Available:
		return info, uiErrorf("no newer version", "keine neuere Version")
	}
	return info, nil
}

func (a *app) updateStatus() updateInfo {
	upd.mu.Lock()
	info := updateInfo{Current: currentVersion(), Channel: a.channel(), Busy: upd.busy, Message: upd.msg, MessageEn: upd.en}
	upd.mu.Unlock()
	info.KeySet = a.cfg.Get("UPDATE_PUBKEY", "") != ""
	if a.updates != nil {
		info.Status = a.updates.Status()
	}
	info.CheckOff = updateCheckOff(a.cfg)
	_, err := os.Stat(filepath.Join(dataDir, "update-pending"))
	info.Pending = err == nil
	if b, err := os.ReadFile(filepath.Join(dataDir, "update-rolledback")); err == nil {
		info.RolledBack = strings.TrimSpace(string(b))
		if info.RolledBack == "" {
			info.RolledBack = "?"
		}
	}
	return info
}

func setUpdateMsg(busy bool, en, de string) {
	upd.mu.Lock()
	upd.busy, upd.msg, upd.en = busy, de, en
	upd.mu.Unlock()
}

// startUpdate lädt die neueste Version und setzt sie in Kraft (im Hintergrund).
func (a *app) startUpdate() error { return a.startUpdateMode(false) }

// startUpdateMode: auto = nächtliche Installation ohne Zutun (update_night.go).
func (a *app) startUpdateMode(auto bool) error {
	key := a.cfg.Get("UPDATE_PUBKEY", "")
	if key == "" {
		return uiErrorf("no UPDATE_PUBKEY set: updates only with install.sh", "kein UPDATE_PUBKEY gesetzt: Updates nur mit install.sh")
	}
	if updateCheckOff(a.cfg) {
		return errCheckOff()
	}
	upd.mu.Lock()
	if upd.busy {
		upd.mu.Unlock()
		return errUpdateRunning()
	}
	upd.busy, upd.auto = true, auto
	upd.mu.Unlock()
	go func() {
		info, err := a.updateAvailable()
		var sig []byte
		if err == nil {
			sig, err = fetchSig(info.sig)
		}
		if err == nil {
			var m release.Manifest
			m, err = checkSignature(sig, key, currentVersion(), hw.Package)
			if err == nil && info.sha != "" && m.SHA256 != info.sha {
				err = uiErrorf("manifest and package signature disagree", "Manifest und Paket-Signatur passen nicht zusammen")
			}
			if err == nil && strings.TrimPrefix(m.Version, "v") != strings.TrimPrefix(info.Latest, "v") {
				err = uiErrorf("version %s was offered, but the package is signed as %s", "Version %s war angeboten, das Paket ist aber als %s signiert", info.Latest, m.Version)
			}
		}
		if err == nil {
			setUpdateMsg(true, "downloading "+info.Latest, "lade "+info.Latest)
			a.updateOutcome("installing " + info.Latest)
			err = a.installURL(info.asset, sig, key)
		}
		var later errPostponed
		if errors.As(err, &later) && a.updates != nil {
			setUpdateMsg(false, "", "")
			a.updates.postpone(info.Latest, string(later))
			return
		}
		if err != nil {
			logf("Update: %v", err)
			setUpdateMsg(false, "Error: "+english(err), "Fehler: "+err.Error())
			a.updateOutcome("installing " + orUnknown(info.Latest) + " failed: " + english(err))
		}
	}()
	return nil
}

// installURL: Paket von url laden und dabei installieren (installPackage), ohne es abzulegen.
func (a *app) installURL(url string, sig []byte, key string) error {
	if strings.HasPrefix(url, "file://") {
		f, err := openMirrorFile(url)
		if err != nil {
			return err
		}
		defer f.Close()
		return a.installPackage(f, sig, key)
	}
	res, err := httpClient.Get(url)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("%s: %s", url, res.Status)
	}
	return a.installPackage(res.Body, sig, key)
}

// installPackage liest das Paket genau einmal aus pkg: Die Prüfsumme läuft über alle gelesenen Bytes, ausgepackt
// werden dabei nur geänderte Dateien. Erst wenn die Prüfsumme der Signatur entspricht, übernimmt apply-update.sh (das
// afterpartyd selbst neu startet); sonst wird die Stufe verworfen. Ausgepackt ist so genau das Geprüfte, auch wenn
// die Quelle währenddessen ausgetauscht wird, und Platz braucht nur, was sich ändert.
func (a *app) installPackage(pkg io.Reader, sig []byte, key string) error {
	return a.installPackageMode(pkg, sig, key, false)
}

// installPackageMode: withoutRollback (nur von Hand, -update-file … -without-rollback) installiert auch ohne Platz
// für die Rücknahme-Kopie; apply-update.sh legt dann keine an.
func (a *app) installPackageMode(pkg io.Reader, sig []byte, key string, withoutRollback bool) error {
	setUpdateMsg(true, "checking signature", "prüfe Signatur")
	m, err := checkSignature(sig, key, currentVersion(), hw.Package)
	if err != nil {
		return err
	}
	if err := acquireUpdateLock(); err != nil {
		return err
	}
	handed := false
	defer func() {
		if !handed {
			releaseUpdateLock()
		}
	}()
	stage := filepath.Join(dataDir, ".stage-web")
	os.RemoveAll(stage)
	setUpdateMsg(true, "unpacking", "packe aus")
	sum := sha256.New()
	n, err := stageChanged(io.TeeReader(io.LimitReader(pkg, maxUpdatePkg), sum), stage, dataDir)
	if err == nil && hex.EncodeToString(sum.Sum(nil)) != m.SHA256 {
		err = uiErrorf("signature does not match: package modified", "Signatur passt nicht: Paket verändert")
	}
	if err == nil {
		err = checkStagedVersion(stage, m.Version)
	}
	upd.mu.Lock()
	auto := upd.auto
	upd.mu.Unlock()
	if err == nil && auto && a.updates != nil {
		err = a.updates.autoRefuses(stage, m.Version)
	}
	if err == nil && !withoutRollback {
		err = checkRollbackSpace(stage)
	}
	if err != nil {
		os.RemoveAll(stage)
		return err
	}
	script := filepath.Join(stage, "apply-update.sh")
	if _, err := os.Stat(script); err != nil {
		script = filepath.Join(dataDir, "apply-update.sh")
	}
	setUpdateMsg(true, fmt.Sprintf("installing %d files, services restart", n), fmt.Sprintf("setze %d Dateien in Kraft, Dienste starten neu", n))
	logf("Update: %d files, handing over to %s", n, script)
	cmd := exec.Command("sh", script, "apply", stage)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Stdout, cmd.Stderr = nil, nil
	cmd.Env = append(os.Environ(), "AFTERPARTY_UPDATE_LOCK=held")
	if withoutRollback {
		logf("Update: installing without a rollback copy (by hand)")
		cmd.Env = append(cmd.Env, "AFTERPARTY_NO_PREV=1")
	}
	if err := cmd.Start(); err != nil { // beendet am Ende auch dieses afterpartyd; der Hook startet das neue
		return err
	}
	// Sperre an apply-update.sh übergeben (es schreibt seine Nummer auch selbst und gibt sie am Ende frei)
	os.WriteFile(filepath.Join(updateLockDir(), "pid"), []byte(strconv.Itoa(cmd.Process.Pid)+"\n"), 0o600)
	handed = true
	go a.applyEnded(cmd, stage, m.Version)
	return nil
}

// applyEnded: apply-update.sh restarts this daemon. If it fails and we are still here, it gave up before that: say so, free
// the space and allow another try.
func (a *app) applyEnded(cmd *exec.Cmd, stage, version string) {
	err := cmd.Wait()
	if err == nil {
		setUpdateMsg(false, "", "")
		return
	}
	os.RemoveAll(stage)
	why := "nothing was installed, see the log hook.log (" + err.Error() + ")"
	logf("Update: %s", why)
	setUpdateMsg(false, "Error: "+why, "Fehler: nichts installiert, siehe Protokoll hook.log ("+err.Error()+")")
	a.updateOutcome("installing " + version + " failed: " + why)
}

// checkStagedVersion: VERSION im Paket ist die signierte Version.
func checkStagedVersion(stage, want string) error {
	b, err := os.ReadFile(filepath.Join(stage, "VERSION"))
	if err != nil || strings.TrimSpace(string(b)) != want {
		return uiErrorf("VERSION in the package is not the signed version %s", "VERSION im Paket ist nicht die signierte Version %s", want)
	}
	return nil
}

// uploadUpdate: Paket und Signatur von Hand hochgeladen (ohne Internetzugang des Lautsprechers).
func (a *app) uploadUpdate(r *http.Request) error {
	key := a.cfg.Get("UPDATE_PUBKEY", "")
	if key == "" {
		return uiErrorf("no UPDATE_PUBKEY set: updates only with install.sh", "kein UPDATE_PUBKEY gesetzt: Updates nur mit install.sh")
	}
	upd.mu.Lock()
	if upd.busy {
		upd.mu.Unlock()
		return errUpdateRunning()
	}
	upd.busy, upd.auto = true, false
	upd.mu.Unlock()
	if err := a.uploadUpdateLocked(r, key); err != nil {
		setUpdateMsg(false, "Error: "+english(err), "Fehler: "+err.Error())
		a.updateOutcome("installing the uploaded package failed: " + english(err))
		return err
	}
	return nil
}

// uploadUpdateLocked: Paket aus dem Formular prüfen und installieren (upd.busy gehalten).
func (a *app) uploadUpdateLocked(r *http.Request, key string) error {
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		return err
	}
	sig := r.FormValue("sig")
	file, _, err := r.FormFile("file")
	if err != nil {
		return uiErrorf("package missing", "Paket fehlt")
	}
	defer file.Close()
	if _, err := checkSignature([]byte(sig), key, currentVersion(), hw.Package); err != nil {
		return err
	}
	return a.installPackage(file, []byte(sig), key)
}

// rollbackUpdate nimmt das letzte Update von Hand zurück.
func rollbackUpdate() error {
	if _, err := os.Stat(filepath.Join(dataDir, ".prev")); err != nil {
		return uiErrorf("no previous version available", "kein voriger Stand vorhanden")
	}
	upd.mu.Lock()
	busy := upd.busy
	upd.mu.Unlock()
	if busy || updateLockHolder() != 0 {
		return errUpdateRunning()
	}
	cmd := exec.Command("sh", filepath.Join(dataDir, "apply-update.sh"), "rollback", "manual")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd.Start()
}

// check verlangt für die Release-Adresse https:// (Pakete werden über sie geladen).
func (v *UpdateSettings) check() error {
	if v.URL != "" && !strings.HasPrefix(v.URL, "https://") && !strings.HasPrefix(v.URL, "file:///data/afterparty/updates/") {
		return uiErrorf("release address must start with https:// (or be a mirror under file:///data/afterparty/updates/)",
			"Release-Adresse muss mit https:// beginnen (oder ein Spiegel unter file:///data/afterparty/updates/ sein)")
	}
	if v.URL != "" {
		if u, err := url.Parse(v.URL); err != nil || (u.Scheme == "https" && u.Hostname() == "") {
			return uiErrorf("release address not valid (check for spaces and typing errors)",
				"Release-Adresse ungültig (auf Leerzeichen und Tippfehler prüfen)")
		}
	}
	if v.Channel != "" && !slices.Contains(release.Channels, v.Channel) {
		return uiErrorf("channel stable or beta", "Kanal stable oder beta")
	}
	if _, _, err := parseWindow(v.AutoWindow); err != nil {
		return err
	}
	return nil
}
