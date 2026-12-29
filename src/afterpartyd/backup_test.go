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

// Own sounds last up to a minute (11 MB): they are in the backup and come back whole. A larger file is refused before
// anything is written, not cut off.
func TestBackupLargeFiles(t *testing.T) {
	old := dataDir
	dataDir = t.TempDir()
	defer func() { dataDir = old }()
	conf := filepath.Join(dataDir, "config")
	os.WriteFile(conf, []byte("DEVICE_NAME=\"A\"\n"), 0o600)
	os.MkdirAll(filepath.Join(dataDir, "sounds"), 0o755)
	sound := bytes.Repeat([]byte("sound..."), 60*48000*4/8)
	tone := filepath.Join(dataDir, "sounds", "tone-alarm.wav")
	os.WriteFile(tone, sound, 0o644)
	os.WriteFile(filepath.Join(dataDir, "sounds", "huge.wav"), make([]byte, backupMaxFile+1), 0o644)
	var b bytes.Buffer
	if err := writeBackup(&b); err != nil {
		t.Fatal(err)
	}
	os.RemoveAll(filepath.Join(dataDir, "sounds"))
	if n, err := restoreBackup(&b); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	if got, _ := os.ReadFile(tone); !bytes.Equal(got, sound) {
		t.Fatalf("sound: %d bytes of %d", len(got), len(sound))
	}
	big := mkTarGz(t, map[string]string{"config": "DEVICE_NAME=\"B\"\n", "sounds/x.wav": string(make([]byte, backupMaxFile+1))})
	if _, err := restoreBackup(bytes.NewReader(big)); err == nil {
		t.Fatal("too large a file accepted")
	}
	if got, _ := os.ReadFile(conf); string(got) != "DEVICE_NAME=\"A\"\n" {
		t.Fatalf("refused backup changed the settings: %s", got)
	}
}

// More sounds than a restore takes: the backup leaves some out and can still be restored.
func TestBackupTotal(t *testing.T) {
	old := dataDir
	dataDir = t.TempDir()
	defer func() { dataDir = old }()
	os.WriteFile(filepath.Join(dataDir, "config"), []byte("DEVICE_NAME=\"A\"\n"), 0o600)
	os.MkdirAll(filepath.Join(dataDir, "sounds"), 0o755)
	for _, n := range []string{"a", "b", "c", "d", "e"} {
		os.WriteFile(filepath.Join(dataDir, "sounds", n+".wav"), make([]byte, 11<<20), 0o644)
	}
	var b bytes.Buffer
	if err := writeBackup(&b); err != nil {
		t.Fatal(err)
	}
	if n, err := restoreBackup(&b); err != nil || n != 4 {
		t.Fatal(n, err)
	}
}
