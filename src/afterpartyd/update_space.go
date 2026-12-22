package main

import (
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"
)

// Platz auf /data vor einem Update (Download, Hochladen, Auspacken): Reicht er nicht, bricht das Update vorher mit
// einer klaren Meldung ab, statt mittendrin an einem vollen Dateisystem zu scheitern (halbe Dateien, Einstellungen
// lassen sich nicht mehr speichern). Die Reserve bleibt für Einstellungen und Protokolle frei. Nach dem Auspacken
// braucht apply-update.sh kaum mehr: die ersetzten Dateien bleiben als Hardlinks in .prev.
const updateReserve = 8 << 20

// dataFree: freier Platz auf /data (false: unbekannt, dann wird nicht geprüft).
var dataFree = func() (int64, bool) {
	var fs syscall.Statfs_t
	if syscall.Statfs(dataDir, &fs) != nil {
		return 0, false
	}
	return int64(fs.Bavail) * int64(fs.Bsize), true
}

func ceilMB(n int64) int64 { return (n + 1<<20 - 1) >> 20 }

// checkSpace: need Bytes und die Reserve müssen auf /data frei sein.
func checkSpace(need int64) error {
	free, ok := dataFree()
	if !ok || free >= need+updateReserve {
		return nil
	}
	return uiErrorf("not enough space on /data: the update needs %d MB plus %d MB reserve, %d MB are free",
		"zu wenig Platz auf /data: das Update braucht %d MB und %d MB Reserve, frei sind %d MB",
		ceilMB(need), int64(updateReserve>>20), free>>20)
}

// checkDataReserve: für Hochgeladenes (Töne, Ersatz für Klänge, Aktivierungswörter, Sicherung zum Zurückspielen):
// need Bytes, und die Reserve bleibt frei, damit Einstellungen, Zustand und Protokolle danach noch Platz haben.
func checkDataReserve(need int64) error {
	free, ok := dataFree()
	if !ok || free >= need+updateReserve {
		return nil
	}
	return uiErrorf("not enough space on /data: this needs %d MB and %d MB stay free for settings and logs, %d MB are free",
		"zu wenig Platz auf /data: das braucht %d MB, und %d MB bleiben für Einstellungen und Protokolle frei, frei sind %d MB",
		ceilMB(need), int64(updateReserve>>20), free>>20)
}

// updateName: Pfad eines Paketeintrags relativ zu /data/afterparty.
func updateName(n string) string { return path.Clean(strings.TrimPrefix(n, "./")) }

// hardlinksWork: lässt dir Hardlinks zu? apply-update.sh sichert ersetzte Dateien als Hardlink nach .prev, sonst als
// Kopie.
var hardlinksWork = func(dir string) bool {
	a := filepath.Join(dir, ".link-test")
	b := a + ".2"
	os.Remove(a)
	os.Remove(b)
	defer os.Remove(a)
	defer os.Remove(b)
	if os.WriteFile(a, nil, 0o600) != nil {
		return false
	}
	return os.Link(a, b) == nil
}

// inplaceFiles: ersetzt apply-update.sh an Ort und Stelle (inplace() dort); in .prev landet eine Kopie.
var inplaceFiles = map[string]bool{"podium.conf": true, "ca-certificates.crt": true}

// rollbackCopyBytes: was die Rücknahme-Kopie (.prev) von apply-update.sh auf /data belegt, für die Dateien der Stufe
// und der Liste .remove: Hardlinks nichts, Kopien die Größe der installierten Datei.
func rollbackCopyBytes(stage string) int64 {
	links := hardlinksWork(dataDir)
	var n int64
	add := func(rel string) {
		if fi, err := os.Lstat(filepath.Join(dataDir, rel)); err == nil && fi.Mode().IsRegular() && (!links || inplaceFiles[rel]) {
			n += fi.Size()
		}
	}
	filepath.WalkDir(stage, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if rel, _ := filepath.Rel(stage, p); rel != "VERSION" && rel != ".remove" {
				add(rel)
			}
		}
		return nil
	})
	if b, err := os.ReadFile(filepath.Join(stage, ".remove")); err == nil {
		for _, l := range strings.Split(string(b), "\n") {
			if l = updateName(strings.TrimSpace(l)); l != "." && !strings.HasPrefix(l, "..") && !filepath.IsAbs(l) {
				add(l)
			}
		}
	}
	return n
}

// checkRollbackSpace: Platz für die Rücknahme-Kopie, nach dem Auspacken. Ohne sie installiert der Lautsprecher nicht
// (die Beobachtung danach könnte nicht zurücknehmen); von Hand geht es mit -without-rollback.
func checkRollbackSpace(stage string) error {
	need := rollbackCopyBytes(stage)
	if need > 0 {
		makeRoom(need)
	}
	free, ok := dataFree()
	if !ok || need == 0 || free >= need+updateReserve {
		return nil
	}
	return uiErrorf("not enough space on /data for the rollback copy: it needs %d MB plus %d MB reserve, %d MB are free; "+
		"not installed (by hand without a rollback copy: afterpartyd -update-file <package> -without-rollback)",
		"zu wenig Platz auf /data für die Rücknahme-Kopie: sie braucht %d MB und %d MB Reserve, frei sind %d MB; "+
			"nicht installiert (von Hand ohne Rücknahme-Kopie: afterpartyd -update-file <Paket> -without-rollback)",
		ceilMB(need), int64(updateReserve>>20), free>>20)
}

// prevFreed: Platz, den das Entfernen der Rücknahme-Kopie (.prev) frei machte: Dateien, deren letzter Link dort liegt
// (ersetzte alte Fassungen); noch installierte, verlinkte Dateien zählen nicht.
func prevFreed() int64 {
	var n int64
	filepath.WalkDir(filepath.Join(dataDir, ".prev"), func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if fi, err := d.Info(); err == nil && fi.Mode().IsRegular() {
			if st, ok := fi.Sys().(*syscall.Stat_t); !ok || st.Nlink <= 1 {
				n += fi.Size()
			}
		}
		return nil
	})
	return n
}

// makeRoom: die Rücknahme-Kopie des installierten Stands bleibt nach der Bestätigung; reicht der Platz für need (mit
// Reserve) erst ohne sie, entfernt das Update sie (apply-update.sh ersetzte sie ohnehin), sonst bleibt sie.
func makeRoom(need int64) {
	free, ok := dataFree()
	prev := filepath.Join(dataDir, ".prev")
	if !ok || free >= need+updateReserve {
		return
	}
	if _, err := os.Stat(prev); err != nil || free+prevFreed() < need+updateReserve {
		return
	}
	if err := os.RemoveAll(prev); err == nil {
		logf("Update: removed the rollback copy of the installed version to make room (%d MB needed)", ceilMB(need))
	}
}
