package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http/httptest"
	"strings"
	"testing"
)

// Meldungen an die Oberfläche: deutsch im Protokoll (Error), englisch und deutsch über die API.
func TestUIError(t *testing.T) {
	inner := uiErrorf("no time", "keine Zeit")
	err := uiErrorf("Alarm %d: %v", "Wecker %d: %v", 2, inner)
	if err.Error() != "Wecker 2: keine Zeit" || english(err) != "Alarm 2: no time" {
		t.Fatalf("%q / %q", err.Error(), english(err))
	}
	if english(errors.New("plain")) != "plain" {
		t.Fatal("ohne Übersetzung: Originaltext")
	}
	wrapped := uiErrorf("read: %w", "lesen: %w", fs.ErrNotExist)
	if !errors.Is(wrapped, fs.ErrNotExist) || english(wrapped) != "read: file does not exist" {
		t.Fatalf("%%w bleibt auspackbar: %q", english(wrapped))
	}
	// fremde Hülle (z. B. url.Error): der übersetzte Teil wird ersetzt
	if got := english(fmt.Errorf("Get x: %w", inner)); got != "Get x: no time" {
		t.Fatalf("fremde Hülle: %q", got)
	}
	rec := httptest.NewRecorder()
	fail(rec, 400, err)
	var body map[string]string
	json.Unmarshal(rec.Body.Bytes(), &body)
	if body["error"] != "Wecker 2: keine Zeit" || body["errorEn"] != "Alarm 2: no time" {
		t.Fatalf("API: %v", body)
	}
}

// Jede Meldung von mediaurl.Check hat eine englische Fassung.
func TestMediaURLEnglish(t *testing.T) {
	for _, u := range []string{"ftp://x", "http://a b", "http://", "http://" + strings.Repeat("a", 5000)} {
		err := checkMediaURL(u)
		if err == nil || english(err) == err.Error() {
			t.Errorf("%q: %v", u, err)
		}
	}
}

// Die Fehlertexte der DNS-Anbieter gibt es auch englisch.
func TestDNSTextsEnglish(t *testing.T) {
	for _, d := range dnsProviders {
		if (d.Need == "") != (d.NeedEn == "") {
			t.Errorf("%s: Need ohne englische Fassung", d.ID)
		}
		for _, f := range d.Fields {
			if f.BadEn == "" {
				t.Errorf("%s/%s: Bad ohne englische Fassung", d.ID, f.Form)
			}
		}
	}
}

// Kommandozeile (z. B. -set-password): beide Sprachen, ohne Übersetzung nur der Text.
func TestCLIText(t *testing.T) {
	if got := cliText(uiErrorf("password: at least 8 characters", "Passwort: mindestens 8 Zeichen")); got != "Passwort: mindestens 8 Zeichen / password: at least 8 characters" {
		t.Fatal(got)
	}
	if got := cliText(errors.New("x")); got != "x" {
		t.Fatal(got)
	}
}
