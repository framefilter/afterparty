package main

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
)

// Sichern und Wiederherstellen der Einstellungen.
//
// Sicherung (tar.gz): Shell-Konfiguration, Einstellungen von afterpartyd, SSH-Schlüssel (erlaubte Schlüssel und die
// Host-Schlüssel, damit der Fingerabdruck gleich bleibt), Bluetooth-Kopplungen, Spotify-Anmeldung. Sie enthält damit
// Geheimnisse (Passwort-Hash, Token von Home Assistant, Schlüssel): sicher aufbewahren.
// Wiederherstellen schreibt nur diese Dateien zurück und startet danach die Dienste neu.
// Diagnosepaket: diag.go.

// Ohne sessions.json: eine Sicherung brächte sonst alte Anmeldungen zurück (ältere Sicherungen: übergangen).
var backupFiles = []string{"config", "afterpartyd.json", "authorized_keys", "host_ed25519", "host_ecdsa", "tokens.json"}
var backupDirs = []string{"bluez/var", "librespot-cache", "sounds", "wake-custom"}

// backupEntry: Name eines Eintrags der Sicherung (bereinigt); skip: übergehen; Fehler: gehört nicht hinein.
func backupEntry(h *tar.Header) (name string, skip bool, err error) {
	name = h.Name
	// Sicherungen von vor den Umbenennungen (Oktober und Dezember 2026)
	if n := path.Clean(strings.TrimPrefix(name, "./")); n == "invoked.json" || n == "leuchtfeuerd.json" {
		name = "afterpartyd.json"
	}
	clean := path.Clean(strings.TrimPrefix(name, "./"))
	if backupSkip(clean) {
		return "", true, nil
	}
	if h.Typeflag != tar.TypeReg || !backupAllowed(name) {
		return "", false, uiErrorf("unexpected file in the backup: %s", "unerwartete Datei in der Sicherung: %s", h.Name)
	}
	return clean, false, nil
}

// backupSkip: Prüfvermerke und Merker eigener Aktivierungswörter gelten nie aus einer Sicherung (nach dem
// Wiederherstellen prüft der Start die Modelle neu), halbe Installationen (.tmp-) gehören nicht hinein.
func backupSkip(rel string) bool {
	if rel == "sessions.json" {
		return true
	}
	if !strings.HasPrefix(rel, "wake-custom/") {
		return false
	}
	ext := path.Ext(rel)
	return ext == ".ok" || ext == ".loading" || ext == ".crashed" || strings.Contains(rel, "/.")
}

func backupAllowed(p string) bool {
	p = path.Clean(strings.TrimPrefix(p, "./"))
	if strings.HasPrefix(p, "../") || strings.HasPrefix(p, "/") {
		return false
	}
	for _, f := range backupFiles {
		if p == f {
			return true
		}
	}
	for _, d := range backupDirs {
		if strings.HasPrefix(p, d+"/") {
			return true
		}
	}
	return false
}

func tarFile(tw *tar.Writer, name string, data []byte, mode int64) error {
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: mode, Size: int64(len(data)), ModTime: time.Now(), Typeflag: tar.TypeReg}); err != nil {
		return err
	}
	_, err := tw.Write(data)
	return err
}

func fileName(prefix, name string) string {
	n := regexp.MustCompile(`[^A-Za-z0-9_-]+`).ReplaceAllString(name, "-")
	return fmt.Sprintf("%s-%s-%s.tar.gz", prefix, strings.Trim(n, "-"), time.Now().Format("2006-01-02"))
}

// One file in a backup, and all of them together. An own sound may last a minute, 11 MB. Making and restoring a backup
// have the same limits, so that every backup can be restored.
const (
	backupMaxFile  = 12 << 20
	backupMaxTotal = 40 << 20
)

// writeBackup schreibt die Sicherung als tar.gz.
func writeBackup(w io.Writer) error {
	gz := gzip.NewWriter(w)
	tw := tar.NewWriter(gz)
	total := 0
	for _, f := range backupFiles {
		if b, err := os.ReadFile(filepath.Join(dataDir, f)); err == nil {
			total += len(b)
			if err := tarFile(tw, f, b, 0o600); err != nil {
				return err
			}
		}
	}
	for _, d := range backupDirs {
		root := filepath.Join(dataDir, d)
		err := filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
			if err != nil || e.IsDir() || !e.Type().IsRegular() {
				return nil
			}
			rel, _ := filepath.Rel(dataDir, p)
			if backupSkip(filepath.ToSlash(rel)) {
				return nil
			}
			fi, err := e.Info()
			if err != nil {
				return nil
			}
			if fi.Size() > backupMaxFile || int64(total)+fi.Size() > backupMaxTotal {
				logf("Backup: %s left out, too large", rel)
				return nil
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return nil
			}
			total += len(b)
			return tarFile(tw, filepath.ToSlash(rel), b, 0o600)
		})
		if err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return gz.Close()
}

// restoreFile schreibt eine Datei der Sicherung (atomar). Abgeschaltetes SSH (sshOff) schaltet eine ältere nicht wieder ein.
// Ebenso bleibt ein ausgeschaltetes Mikrofon aus (micOff).
func restoreFile(name string, data []byte, sshOff, micOff bool) error {
	if name == "afterpartyd.json" && micOff {
		data = withMicOff(data)
	}
	dst := filepath.Join(dataDir, filepath.FromSlash(name))
	os.MkdirAll(filepath.Dir(dst), 0o700)
	tmp := dst + ".restore"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if name == "config" && sshOff {
		if err := (&shellConfig{path: tmp}).Set(map[string]string{"SSH": "off"}); err != nil {
			return err
		}
	}
	return os.Rename(tmp, dst)
}

// withMicOff: saved settings with the microphone turned off; everything else, also what we do not know, stays.
func withMicOff(data []byte) []byte {
	var all, voice map[string]json.RawMessage
	if json.Unmarshal(data, &all) != nil || all == nil {
		return data
	}
	if json.Unmarshal(all["voice"], &voice) != nil || voice == nil {
		voice = map[string]json.RawMessage{}
	}
	voice["muted"] = json.RawMessage("true")
	all["voice"], _ = json.Marshal(voice)
	out, err := json.MarshalIndent(all, "", " ")
	if err != nil {
		return data
	}
	return out
}

// savedMicOff: the microphone is off in the settings on the speaker.
func savedMicOff() bool {
	var s struct{ Voice struct{ Muted bool } }
	b, _ := os.ReadFile(filepath.Join(dataDir, "afterpartyd.json"))
	return json.Unmarshal(b, &s) == nil && s.Voice.Muted
}

// restoreBackup spielt eine Sicherung zurück (nur bekannte Dateien) und startet die Dienste neu.
func restoreBackup(r io.Reader) (int, error) {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return 0, uiErrorf("not a backup (tar.gz): %v", "keine Sicherung (tar.gz): %v", err)
	}
	tr := tar.NewReader(gz)
	type entry struct {
		name string
		data []byte
	}
	var files []entry
	total := 0
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return 0, err
		}
		if h.Typeflag == tar.TypeDir {
			continue
		}
		name, skip, err := backupEntry(h)
		if err != nil {
			return 0, err
		}
		if skip {
			continue
		}
		b, err := io.ReadAll(io.LimitReader(tr, backupMaxFile+1))
		if err != nil {
			return 0, err
		}
		if len(b) > backupMaxFile { // never restore a part of a file
			return 0, uiErrorf("%s in the backup is too large", "%s in der Sicherung ist zu groß", name)
		}
		if total += len(b); total > backupMaxTotal {
			return 0, uiErrorf("backup too large", "Sicherung zu groß")
		}
		files = append(files, entry{name, b})
	}
	hasCfg := false
	for _, f := range files {
		hasCfg = hasCfg || f.name == "config"
	}
	if !hasCfg {
		return 0, uiErrorf("backup has no config", "Sicherung ohne config")
	}
	// erst alles prüfen, dann schreiben (je Datei atomar)
	if err := checkDataReserve(int64(total)); err != nil {
		return 0, err
	}
	sshOff := (&shellConfig{path: filepath.Join(dataDir, "config")}).Get("SSH", "") == "off"
	micOff := savedMicOff()
	for _, f := range files {
		if err := restoreFile(f.name, f.data, sshOff, micOff); err != nil {
			return 0, err
		}
	}
	return len(files), nil
}

// restartAllServices beendet alle Dienste (der Hook startet sie neu, ohne Ausfall zu zählen), zuletzt afterpartyd selbst.
func restartAllServices() {
	self := 0
	for _, d := range serviceDefs() {
		pid := readPid(d.Name)
		if !pidAlive(pid) {
			continue
		}
		os.WriteFile(filepath.Join(runDir, "afterparty-svc-"+d.Name+".expected"), nil, 0o644)
		if d.Name == "afterpartyd" {
			self = pid
			continue
		}
		syscall.Kill(pid, syscall.SIGTERM)
	}
	if self > 0 {
		go func() { time.Sleep(time.Second); syscall.Kill(self, syscall.SIGTERM) }()
	}
}

func sendTarGz(rw http.ResponseWriter, name string, f func(io.Writer) error) {
	rw.Header().Set("Content-Type", "application/gzip")
	rw.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	rw.Header().Set("Cache-Control", "no-store")
	if err := f(rw); err != nil {
		logf("Package %s: %v", name, err)
	}
}
