package main

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

// Die Anmeldeseite lädt nur Dateien, die ohne Sitzung ausgeliefert werden (sonst fehlt ihr Gestaltung oder Sprache);
// alles andere der Oberfläche bleibt hinter der Anmeldung.
func TestLoginPageAssetsPublic(t *testing.T) {
	w := &webServer{login: newLoginState(hashPassword("geheim1"))}
	sub, _ := fs.Sub(webFS, "web")
	srv := httptest.NewServer(w.auth(http.FileServer(http.FS(sub))))
	defer srv.Close()
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	get := func(p string) int {
		r, err := c.Get(srv.URL + p)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		return r.StatusCode
	}
	page, err := fs.ReadFile(sub, "login.html")
	if err != nil {
		t.Fatal(err)
	}
	refs := regexp.MustCompile(`(?:src|href)="([^"#:]+)"`).FindAllStringSubmatch(string(page), -1)
	if len(refs) < 3 {
		t.Fatalf("zu wenige Verweise in login.html: %v", refs)
	}
	for _, m := range refs {
		p := "/" + strings.TrimPrefix(m[1], "/")
		if code := get(p); code != 200 {
			t.Errorf("%s (von login.html) ohne Sitzung: %d, erwartet 200", p, code)
		}
	}
	for _, p := range []string{"/", "/index.html", "/core.js", "/app.js", "/pages/system.js", "/nothere.css"} {
		if code := get(p); code != http.StatusFound {
			t.Errorf("%s ohne Sitzung: %d, erwartet Umleitung zur Anmeldung", p, code)
		}
	}
}

// Jede Datei, die index.html lädt, liegt in der Oberfläche (ein vergessenes Skript bräche die Seite still).
func TestIndexAssetsEmbedded(t *testing.T) {
	sub, _ := fs.Sub(webFS, "web")
	page, err := fs.ReadFile(sub, "index.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range regexp.MustCompile(`(?:src|href)="([^"#:]+)"`).FindAllStringSubmatch(string(page), -1) {
		if _, err := fs.Stat(sub, strings.TrimPrefix(m[1], "/")); err != nil {
			t.Errorf("index.html lädt %s, die Datei fehlt", m[1])
		}
	}
}
