package main

import (
	"bytes"
	"os"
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

// A backup with the microphone on does not turn it on again; one restored onto a speaker with it on changes nothing.
func TestRestoreKeepsMicOff(t *testing.T) {
	old := dataDir
	dataDir = t.TempDir()
	defer func() { dataDir = old }()
	(&shellConfig{path: filepath.Join(dataDir, "config")}).Set(map[string]string{"DEVICE_NAME": "x"})
	file := filepath.Join(dataDir, "afterpartyd.json")
	for _, now := range []bool{true, false} {
		os.WriteFile(file, []byte(`{"timezone":"UTC","voice":{"enabled":true,"muted":false,"mode":"local"},"unknown":7}`), 0o600)
		var b bytes.Buffer
		if err := writeBackup(&b); err != nil {
			t.Fatal(err)
		}
		if now {
			os.WriteFile(file, []byte(`{"voice":{"muted":true}}`), 0o600)
		}
		if _, err := restoreBackup(&b); err != nil {
			t.Fatal(err)
		}
		got, _ := os.ReadFile(file)
		st := loadStore(file)
		if now { // an old backup without the section
			os.WriteFile(file, withMicOff([]byte(`{"timezone":"UTC"}`)), 0o600)
			if v := loadStore(file).S.Voice; !v.Muted || !v.Enabled || v.Mic == "" {
				t.Fatalf("without the section: %+v", v)
			}
			os.WriteFile(file, got, 0o600)
		}
		if savedMicOff() != now || !st.S.Voice.Enabled || st.S.Timezone != "UTC" || !bytes.Contains(got, []byte("unknown")) {
			t.Fatalf("off before %v: %s", now, got)
		}
	}
}
