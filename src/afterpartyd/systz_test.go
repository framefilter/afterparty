package main

import (
	"os"
	"path/filepath"
	"testing"
)

// zoneFixture legt ein Zeitzonen-Verzeichnis mit zwei Zonen und einen Link auf die erste an (wie der Invoke:
// /etc/localtime -> /data/localtime -> /usr/share/zoneinfo/America/Los_Angeles).
func zoneFixture(t *testing.T) (dir, link string) {
	t.Helper()
	dir = t.TempDir()
	for _, z := range []string{"America/Los_Angeles", "America/New_York"} {
		p := filepath.Join(dir, "zoneinfo", z)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("TZif2"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	link = filepath.Join(dir, "localtime")
	if err := os.Symlink(filepath.Join(dir, "zoneinfo", "America/Los_Angeles"), link); err != nil {
		t.Fatal(err)
	}
	return dir, link
}

func TestSystemZoneFollowsSetting(t *testing.T) {
	dir, link := zoneFixture(t)
	z := sysZone{link: link, zoneDir: filepath.Join(dir, "zoneinfo")}
	if err := z.Apply("America/New_York"); err != nil {
		t.Fatal(err)
	}
	got, err := os.Readlink(link)
	if err != nil || got != filepath.Join(dir, "zoneinfo", "America/New_York") {
		t.Fatalf("Link zeigt auf %q (%v), erwartet New York", got, err)
	}
	// unverändert: nichts anfassen
	if err := z.Apply("America/New_York"); err != nil {
		t.Fatal(err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".localtime*")); len(left) > 0 {
		t.Fatalf("Zwischendatei liegen geblieben: %v", left)
	}
}

func TestSystemZoneRejectsUnknown(t *testing.T) {
	dir, link := zoneFixture(t)
	z := sysZone{link: link, zoneDir: filepath.Join(dir, "zoneinfo")}
	for _, tz := range []string{"Europe/Berlin", "../localtime", "/etc/passwd", "", "America/../America/New_York"} {
		if err := z.Apply(tz); err == nil {
			t.Errorf("%q angenommen", tz)
		}
	}
	if got, _ := os.Readlink(link); got != filepath.Join(dir, "zoneinfo", "America/Los_Angeles") {
		t.Fatalf("Link verändert: %q", got)
	}
}

// Ohne Link (Zielgerät führt die Systemzeitzone selbst, z. B. generic): nichts tun, kein Fehler.
func TestSystemZoneWithoutLink(t *testing.T) {
	if err := (sysZone{}).Apply("America/New_York"); err != nil {
		t.Fatal(err)
	}
}
