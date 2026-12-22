package main

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Pakete für ein Update werden genau einmal gelesen (installPackage): Prüfsumme und Auspacken sehen dieselben Bytes,
// abgelegt wird nur, was sich ändert. Signaturen werden in den Speicher gelesen; Pakete und Signaturen aus Dateien
// müssen normale Dateien sein (keine symbolischen Links).

const (
	maxUpdatePkg = 300 << 20
	maxUpdateSig = 4096
)

// updateEntryRead: nach jedem gelesenen Paketeintrag aufgerufen (Tests verändern hier die Quelle).
var updateEntryRead = func() {}

// copyIfDifferent: size Byte aus r nach dst, aber nur, wenn sie sich vom Inhalt der Datei installed unterscheiden
// ("" = immer schreiben). Verglichen wird stückweise beim Lesen; erst an der ersten Abweichung entsteht dst (der gleiche
// Anfang kommt aus installed). Platz auf /data wird vor dem Schreiben geprüft. false: gleich, nichts geschrieben.
func copyIfDifferent(dst string, r io.Reader, size int64, installed string) (bool, error) {
	var old *os.File
	if installed != "" {
		if fi, err := os.Lstat(installed); err == nil && fi.Mode().IsRegular() && fi.Size() == size {
			old, _ = os.Open(installed)
		}
	}
	var same int64
	if old != nil {
		defer old.Close()
		a, b := make([]byte, 64<<10), make([]byte, 64<<10)
		for {
			n, err := io.ReadFull(r, a)
			if n > 0 {
				if m, _ := io.ReadFull(old, b[:n]); m != n || !bytes.Equal(a[:n], b[:n]) {
					return true, writeStaged(dst, size, io.MultiReader(io.NewSectionReader(old, 0, same), bytes.NewReader(a[:n]), r))
				}
				same += int64(n)
			}
			if err == io.EOF || err == io.ErrUnexpectedEOF {
				if same != size {
					return false, io.ErrUnexpectedEOF
				}
				return false, nil
			}
			if err != nil {
				return false, err
			}
		}
	}
	return true, writeStaged(dst, size, r)
}

// writeStaged: neue Datei dst mit size Byte aus r, nach der Platzprüfung (dafür darf die alte Rücknahme-Kopie weichen).
func writeStaged(dst string, size int64, r io.Reader) error {
	makeRoom(size)
	if err := checkSpace(size); err != nil {
		return err
	}
	os.MkdirAll(filepath.Dir(dst), 0o755)
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return err
	}
	n, err := io.Copy(f, r)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && n != size {
		err = io.ErrUnexpectedEOF
	}
	return err
}

// openRegular: path zum Lesen öffnen; nur eine normale Datei, kein symbolischer Link.
func openRegular(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if errors.Is(err, syscall.ELOOP) {
		return nil, uiErrorf("%s: symbolic links are refused", "%s: symbolische Links werden abgelehnt", path)
	}
	if err != nil {
		return nil, uiErrorf("cannot open %s: %v", "%s lässt sich nicht öffnen: %v", path, err)
	}
	if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() {
		f.Close()
		return nil, uiErrorf("%s is not a regular file", "%s ist keine normale Datei", path)
	}
	return f, nil
}

// readSig: Signatur aus einer normalen Datei (kein Link), höchstens 4 KB.
func readSig(path string) ([]byte, error) {
	f, err := openRegular(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, maxUpdateSig))
}

// fetchSig: Signatur von url, höchstens 4 KB.
func fetchSig(url string) ([]byte, error) {
	if strings.HasPrefix(url, "file://") {
		return fetchLimited(url, maxUpdateSig)
	}
	c := &http.Client{Timeout: 30 * time.Second}
	res, err := c.Get(url)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, uiErrorf("%s: %s", "%s: %s", url, res.Status)
	}
	return io.ReadAll(io.LimitReader(res.Body, maxUpdateSig))
}
