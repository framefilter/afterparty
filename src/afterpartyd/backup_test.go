package main

import (
	"bytes"
	"path/filepath"
	"testing"
)

// Eine Sicherung aus der Zeit mit SSH schaltet abgeschaltetes SSH nicht wieder ein.
func TestRestoreKeepsSSHOff(t *testing.T) {
	old := dataDir
	dataDir = t.TempDir()
	defer func() { dataDir = old }()
	c := &shellConfig{path: filepath.Join(dataDir, "config")}
	c.Set(map[string]string{"SSH": "on", "DEVICE_NAME": "Alt"})
	var b bytes.Buffer
	if err := writeBackup(&b); err != nil {
		t.Fatal(err)
	}
	c.Set(map[string]string{"SSH": "off", "DEVICE_NAME": "Neu"})
	if _, err := restoreBackup(&b); err != nil {
		t.Fatal(err)
	}
	c = &shellConfig{path: c.path}
	if c.Get("SSH", "") != "off" || c.Get("DEVICE_NAME", "") != "Alt" {
		t.Fatalf("SSH %q, Name %q", c.Get("SSH", ""), c.Get("DEVICE_NAME", ""))
	}
}
