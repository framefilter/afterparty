package main

import (
	"afterparty/mediaurl"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
)

// Modelle aus dem Netz: per Link (Beschreibung .json, das Modell daneben wie in microWakeWord und Home Assistant) und
// aus Home Assistant (esphome_wake.go). Nur http(s), mit Grenzen; Größe und Prüfsumme vor dem Prüfen.

var sha256Hex = regexp.MustCompile(`^[0-9a-f]{64}$`)

// fetchWakeFile: höchstens max Bytes; mehr ist ein Fehler, kein abgeschnittenes Modell.
func fetchWakeFile(ctx context.Context, u string, max int) ([]byte, error) {
	if err := mediaurl.Check(u); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Afterparty")
	resp, err := mediaClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return nil, uiErrorf("HTTP %d from %s", "HTTP %d von %s", resp.StatusCode, u)
	}
	r := resp.Body
	b, err := io.ReadAll(io.LimitReader(r, int64(max)+1))
	if err != nil {
		return nil, err
	}
	if len(b) > max {
		return nil, uiErrorf("file at %s too large", "Datei unter %s zu groß", u)
	}
	return b, nil
}

// wakeModelURL: Adresse des Modells zur Beschreibung (Feld "model", sonst <name>.tflite daneben; nur daneben oder
// darunter, nie auf einem anderen Rechner).
func wakeModelURL(jsonURL string, manifest []byte) (string, error) {
	base, err := url.Parse(jsonURL)
	if err != nil {
		return "", err
	}
	var m struct {
		Model string `json:"model"`
	}
	json.Unmarshal(manifest, &m)
	name := m.Model
	if name == "" {
		name = strings.TrimSuffix(path.Base(base.Path), ".json") + ".tflite"
	}
	ref, err := url.Parse(name)
	if err != nil || ref.IsAbs() || ref.Host != "" || strings.HasPrefix(name, "/") || strings.Contains(name, "..") {
		return "", uiErrorf("model must be next to the description", "das Modell muss neben der Beschreibung liegen")
	}
	return base.ResolveReference(ref).String(), nil
}

func sha256Of(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

// importWakeLink: Beschreibung und Modell per Link laden, prüfen, installieren (user_<Wortform>). Mit Prüfsumme muss
// sie passen; ohne zeigt die Weboberfläche die gemessene.
func (a *app) importWakeLink(jsonURL, want string) (wakeModel, error) {
	want = strings.ToLower(strings.TrimSpace(want))
	if want != "" && !sha256Hex.MatchString(want) {
		return wakeModel{}, uiErrorf("SHA-256 must be 64 hex digits", "SHA-256 muss aus 64 Hex-Ziffern bestehen")
	}
	if !strings.HasSuffix(strings.ToLower(strings.SplitN(jsonURL, "?", 2)[0]), ".json") {
		return wakeModel{}, uiErrorf("link to the model description (.json) expected", "Link auf die Beschreibung des Modells (.json) erwartet")
	}
	ctx, cancel := context.WithTimeout(context.Background(), haDownloadTime)
	defer cancel()
	manifest, err := fetchWakeFile(ctx, jsonURL, wakeJSONMax)
	if err != nil {
		return wakeModel{}, err
	}
	m, bad := readWakeManifest(manifest)
	if bad != nil {
		return wakeModel{}, &uiError{en: bad.Error, de: bad.ErrorDe}
	}
	mu, err := wakeModelURL(jsonURL, manifest)
	if err != nil {
		return wakeModel{}, err
	}
	model, err := fetchWakeFile(ctx, mu, wakeMaxModel)
	if err != nil {
		return wakeModel{}, err
	}
	if want != "" && sha256Of(model) != want {
		return wakeModel{}, uiErrorf("SHA-256 of the model does not match", "SHA-256 des Modells passt nicht")
	}
	return a.installWake("user", wakeID(m.WakeWord), manifest, model)
}
