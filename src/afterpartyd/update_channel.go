package main

// Kanal-Manifeste (Format: relsign/release Channel): je Kanal eine signierte manifest.json als Release-Asset, wie bei
// TECHO5. stable = .../releases/latest/download/manifest.json, beta = das fortlaufende Vorab-Release "beta"
// (.../releases/download/beta/manifest.json); Asset-Adressen statt der GitHub-API, die nur 60 Anfragen je Stunde
// erlaubt. Ein Spiegel-Verzeichnis (Release-Adresse endet auf "/", auch file:///data/afterparty/updates/ auf dem Gerät
// selbst) hat <kanal>/manifest.json. Geprüft wird das Manifest mit UPDATE_PUBKEY und danach wie bisher das Paket.

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"relsign/release"
)

var githubAPIRe = regexp.MustCompile(`^https://api\.github\.com/repos/([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+)/releases/latest$`)

// updateHTTP: Client für Manifeste (Tests ersetzen ihn)
var updateHTTP = &http.Client{Timeout: 20 * time.Second, CheckRedirect: httpsOnlyRedirect}

// httpsOnlyRedirect: Weiterleitungen nur auf https (GitHub leitet Assets auf seinen Speicher weiter)
func httpsOnlyRedirect(r *http.Request, via []*http.Request) error {
	if r.URL.Scheme != "https" {
		return fmt.Errorf("redirect to %s refused (https only)", r.URL.Scheme)
	}
	if len(via) >= 5 {
		return fmt.Errorf("too many redirects")
	}
	return nil
}

var errNotFound = errors.New("not found")

// manifestURL: Adresse des Manifests für den Kanal; false = alte Release-API (kein Manifest).
func manifestURL(base, ch string) (string, bool) {
	if m := githubAPIRe.FindStringSubmatch(base); m != nil {
		root := "https://github.com/" + m[1] + "/" + m[2] + "/releases"
		if ch == "beta" {
			return root + "/download/beta/manifest.json", true
		}
		return root + "/latest/download/manifest.json", true
	}
	if strings.HasSuffix(base, "/") && (strings.HasPrefix(base, "https://") || strings.HasPrefix(base, "file:///")) {
		return base + ch + "/manifest.json", true
	}
	return "", false
}

// channel: the one the owner chose. Without a choice a test version (vX.Y.Z-N-gHASH) follows the test versions, a finished
// one the finished releases: so a speaker set up before the first release gets its updates and then moves on by itself.
func (a *app) channel() string {
	switch c := a.st.Snapshot().Update.Channel; {
	case c == "beta", c == "" && describeRe.MatchString(currentVersion()):
		return "beta"
	}
	return "stable"
}

// openMirrorFile: file://-Adresse, nur unter dataDir/updates und nur normale Dateien.
func openMirrorFile(u string) (*os.File, error) {
	p, err := url.Parse(u)
	if err != nil || p.Host != "" {
		return nil, uiErrorf("invalid file address %s", "ungültige Datei-Adresse %s", u)
	}
	dir := filepath.Join(dataDir, "updates") + "/"
	clean := filepath.Clean(p.Path)
	if !strings.HasPrefix(clean, dir) {
		return nil, uiErrorf("%s is outside %s", "%s liegt außerhalb von %s", clean, dir)
	}
	if st, err := os.Lstat(clean); err != nil || !st.Mode().IsRegular() {
		return nil, errNotFound
	}
	return os.Open(clean)
}

// fetchLimited lädt höchstens max Bytes von https:// oder einer Spiegel-Datei.
func fetchLimited(u string, max int64) ([]byte, error) {
	var r io.ReadCloser
	switch {
	case strings.HasPrefix(u, "file://"):
		f, err := openMirrorFile(u)
		if err != nil {
			return nil, err
		}
		r = f
	case strings.HasPrefix(u, "https://"):
		res, err := updateHTTP.Get(u)
		if err != nil {
			return nil, err
		}
		if res.StatusCode == http.StatusNotFound {
			res.Body.Close()
			return nil, errNotFound
		}
		if res.StatusCode != 200 {
			res.Body.Close()
			return nil, fmt.Errorf("%s: %s", u, res.Status)
		}
		r = res.Body
	default:
		return nil, uiErrorf("%s: only https:// or a mirror file", "%s: nur https:// oder eine Spiegel-Datei", u)
	}
	defer r.Close()
	b, err := io.ReadAll(io.LimitReader(r, max+1))
	if err == nil && int64(len(b)) > max {
		err = fmt.Errorf("%s: larger than %d bytes", u, max)
	}
	return b, err
}

// checkManifest liest und prüft das Manifest unter u; missing (zweiter Wert): es gibt keins (404).
func (a *app) checkManifest(info updateInfo, u string) (updateInfo, bool, error) {
	ch := a.channel()
	info.Channel = ch
	if a.clock().Year() < 2025 {
		return info, false, uiErrorf("clock not set yet: no update check", "Uhr noch nicht gestellt: keine Update-Prüfung")
	}
	body, err := fetchLimited(u, release.MaxChannelSize)
	if err == nil {
		var sig []byte
		if sig, err = fetchLimited(u+".sig", maxUpdateSig); err == nil {
			return a.readManifest(info, body, sig, ch)
		}
	}
	if errors.Is(err, errNotFound) {
		return info, true, uiErrorf("no %s channel published (%s)", "kein Kanal %s veröffentlicht (%s)", ch, u)
	}
	return info, false, uiErrorf("release channel not reachable: %v", "Release-Kanal nicht erreichbar: %v", err)
}

func (a *app) readManifest(info updateInfo, body, sig []byte, ch string) (updateInfo, bool, error) {
	pk, err := base64.StdEncoding.DecodeString(strings.TrimSpace(a.cfg.Get("UPDATE_PUBKEY", "")))
	if err != nil || len(pk) != ed25519.PublicKeySize {
		return info, false, uiErrorf("no UPDATE_PUBKEY set: the channel cannot be checked", "kein UPDATE_PUBKEY gesetzt: der Kanal lässt sich nicht prüfen")
	}
	c, err := release.VerifyChannel(body, sig, pk, ch)
	if err != nil && strings.Contains(err.Error(), "signature does not match") {
		info.KeyMismatch = true
		return info, false, nil
	}
	if err != nil {
		return info, false, uiErrorf("manifest refused: %v", "Manifest abgelehnt: %v", err)
	}
	info.Latest, info.Name, info.Notes, info.ReleaseURL = c.Version, c.Title, c.Notes, c.ReleaseURL
	p, ok := c.Packages[hw.Package]
	newer, _ := isNewer(c.Version, info.Current)
	if ok {
		info.asset, info.sig, info.sha = p.URL, p.Sig, p.SHA256
	}
	info.Available = ok && newer
	return info, false, nil
}
