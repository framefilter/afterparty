// Package release: Signatur eines Release-Pakets (Datei <paket>.sig), geschrieben von relsign, geprüft von afterpartyd
// und install.sh --prebuilt. Die Signatur deckt Version, Zielgerät und Prüfsumme gemeinsam ab, damit ein altes Paket
// nicht als neues und ein Paket für ein anderes Gerät nicht als passendes gilt:
//
//	afterparty-release-v2 (bis Release 6 signiert: mit dem früheren Namen, headerOld)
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
	"slices"
	"strconv"
	"strings"
)

// Kopfzeile: Teil des signierten Formats. Bis Release 6 trug sie den früheren Namen, und Lautsprecher mit Release 5
// prüfen nur sie. Wechsel in zwei Schritten (FORK_NOTES.md, "Signature header"): Release 6 prüft beide und signierte
// mit der alten, ab Release 7 wird mit der neuen signiert. Die alte bleibt in der Prüfung, bis Lautsprecher mit
// Release 5 oder 6 kaum noch vorkommen.
const (
	headerOld  = "leuchtfeuer-release-v2"
	headerNew  = "afterparty-release-v2"
	signHeader = headerNew
)

var acceptHeaders = []string{headerNew, headerOld}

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

func (m Manifest) message(h string) []byte {
	return []byte(h + "\nversion: " + m.Version + "\ntarget: " + m.Target + "\nsha256: " + m.SHA256 + "\n")
}

// Sign liefert den Inhalt der .sig-Datei.
func Sign(priv ed25519.PrivateKey, m Manifest) ([]byte, error) { return sign(priv, m, signHeader) }

func sign(priv ed25519.PrivateKey, m Manifest, h string) ([]byte, error) {
	if err := m.check(); err != nil {
		return nil, err
	}
	msg := m.message(h)
	return append(msg, []byte("signature: "+base64.StdEncoding.EncodeToString(ed25519.Sign(priv, msg))+"\n")...), nil
}

// Verify liest eine .sig-Datei und prüft die Signatur. Ob die Prüfsumme zum Paket passt, prüft der Aufrufer (Digest).
func Verify(sig []byte, pub ed25519.PublicKey) (Manifest, error) {
	return verify(sig, pub, acceptHeaders)
}

func verify(sig []byte, pub ed25519.PublicKey, accept []string) (Manifest, error) {
	lines := strings.Split(strings.TrimRight(string(sig), "\n"), "\n")
	if len(lines) != 5 || !slices.Contains(accept, lines[0]) {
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
	if err != nil || len(pub) != ed25519.PublicKeySize || !ed25519.Verify(pub, m.message(lines[0]), raw) {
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
