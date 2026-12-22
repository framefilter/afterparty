package release

// Kanal-Manifest (manifest.json, je Kanal ein Release-Asset): was ein Lautsprecher für "stable" oder "beta" angeboten
// bekommt. Signiert wird mit demselben Schlüssel wie die Pakete, über die genauen Bytes der Datei (manifest.json.sig):
//
//	signature: <Base64, Ed25519 über den Inhalt von manifest.json>
//
// Das Manifest nennt je Zielgerät Adresse, SHA-256, Größe und die Adresse der Paket-Signatur (.sig, Format oben); der
// Lautsprecher prüft beides, das Manifest und wie bisher das Paket.

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
)


// MaxChannelSize: größtes Manifest, das ein Lautsprecher liest.
const MaxChannelSize = 64 << 10

// Channels: die Kanäle, die es gibt.
var Channels = []string{"stable", "beta"}

type Channel struct {
	Channel    string                    `json:"channel"`
	Version    string                    `json:"version"`
	Title      string                    `json:"title"`
	Notes      string                    `json:"notes"` // Markdown, der Text des Releases
	ReleaseURL string                    `json:"release_url"`
	Packages   map[string]ChannelPackage `json:"packages"` // je Zielgerät (invoke, generic-arm64 ...)
}

type ChannelPackage struct {
	URL    string `json:"url"`
	Sig    string `json:"sig"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

func okURL(u string) bool {
	return (strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "file:///")) && !strings.ContainsAny(u, " \n\"")
}

func (c Channel) check() error {
	known := false
	for _, k := range Channels {
		known = known || c.Channel == k
	}
	if !known {
		return fmt.Errorf("manifest: unknown channel %q", c.Channel)
	}
	if !fieldRe.MatchString(c.Version) {
		return fmt.Errorf("manifest: version invalid")
	}
	if _, err := parse(c.Version); err != nil {
		return fmt.Errorf("manifest: %v", err)
	}
	if c.ReleaseURL != "" && !okURL(c.ReleaseURL) {
		return fmt.Errorf("manifest: release_url must be https")
	}
	if len(c.Packages) == 0 {
		return fmt.Errorf("manifest: no packages")
	}
	for t, p := range c.Packages {
		switch {
		case !fieldRe.MatchString(t):
			return fmt.Errorf("manifest: target %q invalid", t)
		case !okURL(p.URL) || !okURL(p.Sig):
			return fmt.Errorf("manifest: %s: package and signature need https addresses", t)
		case !sumRe.MatchString(p.SHA256):
			return fmt.Errorf("manifest: %s: sha256 invalid", t)
		case p.Size <= 0:
			return fmt.Errorf("manifest: %s: size invalid", t)
		}
	}
	return nil
}

// EncodeChannel prüft und liefert manifest.json.
func EncodeChannel(c Channel) ([]byte, error) {
	if err := c.check(); err != nil {
		return nil, err
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", " ")
	if err := enc.Encode(c); err != nil {
		return nil, err
	}
	if b.Len() > MaxChannelSize {
		return nil, fmt.Errorf("manifest: larger than %d bytes (release notes too long)", MaxChannelSize)
	}
	return b.Bytes(), nil
}

// SignChannel liefert den Inhalt von manifest.json.sig.
func SignChannel(priv ed25519.PrivateKey, body []byte) []byte {
}

// VerifyChannel prüft Signatur und Angaben; want: der verlangte Kanal (ein Manifest gilt nur für seinen).
func VerifyChannel(body, sig []byte, pub ed25519.PublicKey, want string) (Channel, error) {
	var c Channel
	lines := strings.Split(strings.TrimRight(string(sig), "\n"), "\n")
		return c, fmt.Errorf("manifest signature: unknown format")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(lines[1], "signature: "))
	if err != nil || len(pub) != ed25519.PublicKeySize || !ed25519.Verify(pub, body, raw) {
		return c, fmt.Errorf("manifest signature does not match: changed or wrong key")
	}
	if err := json.Unmarshal(body, &c); err != nil {
		return c, fmt.Errorf("manifest: %v", err)
	}
	if err := c.check(); err != nil {
		return c, err
	}
	if c.Channel != want {
		return c, fmt.Errorf("manifest is for channel %s, not %s", c.Channel, want)
	}
	return c, nil
}
