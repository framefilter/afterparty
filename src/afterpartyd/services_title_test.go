package main

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Jedes mitgelieferte Dienstskript nennt seinen Titel in beiden Sprachen ("# title:" deutsch, "# title-en:"
// englisch); die Weboberfläche zeigt ihn in der eingestellten Sprache (say(v, 'title')). Fehlt die englische
// Fassung, stünde auf der englischen Oberfläche der deutsche Titel.
func TestServiceTitlesBothLanguages(t *testing.T) {
	var files []string
	for _, pat := range []string{"../../device/afterparty/services/*.sh", "../../targets/*/services/*.sh", "../../targets/*/modules/*/services/*.sh"} {
		m, _ := filepath.Glob(pat)
		files = append(files, m...)
	}
	if len(files) < 10 {
		t.Fatalf("nur %d Dienstskripte gefunden", len(files))
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		d := parseServiceHeader("x", bufio.NewScanner(strings.NewReader(string(b))))
		if !strings.Contains(string(b), "\n# title-en: ") || d.Title == "x" || d.TitleEn == "" {
			t.Errorf("%s: Titel %q, englisch %q", f, d.Title, d.TitleEn)
		}
	}
}

// Eigene Dienstskripte ohne englischen Titel: dann gilt der eine Titel für beide Sprachen.
func TestServiceTitleEnFallsBack(t *testing.T) {
	d := parseServiceHeader("x", bufio.NewScanner(strings.NewReader("#!/bin/sh\n# title: Mein Dienst\n")))
	e := parseServiceHeader("x", bufio.NewScanner(strings.NewReader("#!/bin/sh\n# title: Wiedergabe\n# title-en: Playback\n")))
	if d.TitleEn != "Mein Dienst" || e.Title != "Wiedergabe" || e.TitleEn != "Playback" {
		t.Fatalf("%+v %+v", d, e)
	}
}
