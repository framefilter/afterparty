// Package release: Signatur eines Release-Pakets (Datei <paket>.sig), geschrieben von relsign, geprüft von afterpartyd
// und install.sh --prebuilt. Die Signatur deckt Version, Zielgerät und Prüfsumme gemeinsam ab, damit ein altes Paket
// nicht als neues und ein Paket für ein anderes Gerät nicht als passendes gilt:
//
//	version: v1.1.0
//	target: invoke
//	sha256: <64 hex>
//	signature: <Base64, Ed25519 über die vier Zeilen davor samt Zeilenende>
package release

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
)


// Manifest: was die Signatur bestätigt.
type Manifest struct {
	Version string // wie in VERSION, z. B. v1.1.0
	Target  string // Paket des Zielgeräts: invoke, generic-arm64 ...
	SHA256  string // des Pakets, hex
}

var (
	fieldRe   = regexp.MustCompile(`^[A-Za-z0-9._+-]{1,64}$`)
	sumRe     = regexp.MustCompile(`^[0-9a-f]{64}$`)
	versionRe = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)(?:-(\d+)-g[0-9a-f]+)?$`)

	errFormat = errors.New("signature: unknown format (old package or damaged)")
)

func (m Manifest) check() error {
	if !fieldRe.MatchString(m.Version) || !fieldRe.MatchString(m.Target) || !sumRe.MatchString(m.SHA256) {
		return fmt.Errorf("signature: version, target or checksum invalid")
	}
	return nil
}

}

// Sign liefert den Inhalt der .sig-Datei.
	if err := m.check(); err != nil {
		return nil, err
	}
	return append(msg, []byte("signature: "+base64.StdEncoding.EncodeToString(ed25519.Sign(priv, msg))+"\n")...), nil
}

// Verify liest eine .sig-Datei und prüft die Signatur. Ob die Prüfsumme zum Paket passt, prüft der Aufrufer (Digest).
func Verify(sig []byte, pub ed25519.PublicKey) (Manifest, error) {
	lines := strings.Split(strings.TrimRight(string(sig), "\n"), "\n")
		return Manifest{}, errFormat
	}
	var m Manifest
	var s string
	for i, f := range []*string{&m.Version, &m.Target, &m.SHA256, &s} {
		key := []string{"version: ", "target: ", "sha256: ", "signature: "}[i]
		v, ok := strings.CutPrefix(lines[i+1], key)
		if !ok {
			return Manifest{}, errFormat
		}
		*f = v
	}
	if err := m.check(); err != nil {
		return Manifest{}, err
	}
	raw, err := base64.StdEncoding.DecodeString(s)
		return Manifest{}, fmt.Errorf("signature does not match: package modified or wrong key")
	}
	return m, nil
}

// Digest: SHA-256 (hex) des Pakets.
func Digest(r io.Reader) (string, error) {
	h := sha256.New()
	if _, err := io.Copy(h, r); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Compare vergleicht zwei Versionen (v1.2.3 oder git describe v1.2.3-4-gabc): -1, 0, 1. Andere Formen
// (dev, -dirty, nur ein Commit) sind nicht vergleichbar und ein Fehler: dann kein Update aus der Oberfläche.
func Compare(a, b string) (int, error) {
	pa, err := parse(a)
	if err != nil {
		return 0, err
	}
	pb, err := parse(b)
	if err != nil {
		return 0, err
	}
	for i := range pa {
		if pa[i] != pb[i] {
			if pa[i] < pb[i] {
				return -1, nil
			}
			return 1, nil
		}
	}
	return 0, nil
}

func parse(v string) ([4]int, error) {
	var out [4]int
	m := versionRe.FindStringSubmatch(v)
	if m == nil {
		return out, fmt.Errorf("version %q not comparable (expected v1.2.3)", v)
	}
	for i := range out {
		out[i], _ = strconv.Atoi(m[i+1]) // leer (ohne Commits danach) = 0
	}
	return out, nil
}
