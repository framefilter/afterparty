package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Something in the lock's place that is not a folder of ours (any program may write to /run) blocks nothing: it is moved
// aside, and what it points to stays as it is.
func TestForeignUpdateLock(t *testing.T) {
	old := runDir
	runDir = t.TempDir()
	t.Cleanup(func() { runDir = old })
	elsewhere := t.TempDir()
	pid := filepath.Join(elsewhere, "pid")
	os.WriteFile(pid, []byte("1\n"), 0o600)
	if err := os.Symlink(elsewhere, updateLockDir()); err != nil {
		t.Fatal(err)
	}
	if h := updateLockHolder(); h != 0 {
		t.Fatalf("holder %d, want none", h)
	}
	if err := acquireUpdateLock(); err != nil {
		t.Fatal(err)
	}
	if h := updateLockHolder(); h != os.Getpid() {
		t.Fatalf("holder %d, want this process", h)
	}
	releaseUpdateLock()
	if b, _ := os.ReadFile(pid); string(b) != "1\n" {
		t.Fatalf("the other folder was changed: %q", b)
	}
}

// SEC-8/REL-7: Ein Update oder Rückfall zur Zeit. Hält ein lebender Prozess die Sperre von apply-update.sh, packt
// afterpartyd nichts aus (die Stufe des anderen bleibt), nimmt keinen Upload an und startet keinen Rückfall.
func TestUpdateLockExclusive(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	cfg := updateDir(t, pub)
	os.WriteFile(filepath.Join(dataDir, "apply-update.sh"), []byte("exit 0\n"), 0o755)
	pkg := signedPkg(t, priv, map[string]string{"VERSION": "v1.1.0\n", "bin/afterpartyd": "neu"})
	lock := updateLockDir()
	os.MkdirAll(lock, 0o700)
	os.WriteFile(filepath.Join(lock, "pid"), []byte(strconv.Itoa(os.Getpid())), 0o600)
	t.Cleanup(func() { os.RemoveAll(lock) })
	other := filepath.Join(dataDir, ".stage-web", "bin", "von-anderem")
	os.MkdirAll(filepath.Dir(other), 0o755)
	os.WriteFile(other, []byte("x"), 0o644)

	if err := updateFromFile(cfg, pkg); err == nil || !strings.Contains(english(err), "already running") {
		t.Fatalf("zweites Update: %v", englishErr{err})
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatal("Stufe des laufenden Updates gelöscht")
	}
	os.MkdirAll(filepath.Join(dataDir, ".prev"), 0o755)
	if err := rollbackUpdate(); err == nil || !strings.Contains(english(err), "already running") {
		t.Fatalf("Rückfall: %v", englishErr{err})
	}

	// verwaiste Sperre (Prozess beendet): übernommen
	dead := exec.Command("true")
	dead.Run()
	os.WriteFile(filepath.Join(lock, "pid"), []byte(strconv.Itoa(dead.Process.Pid)), 0o600)
	os.RemoveAll(filepath.Join(dataDir, ".stage-web"))
	if err := updateFromFile(cfg, pkg); err != nil {
		t.Fatalf("verwaiste Sperre: %v", englishErr{err})
	}
}

// Upload während eines laufenden Updates (busy): abgelehnt, bevor etwas gelesen oder ausgepackt wird.
func TestUploadRefusedWhileBusy(t *testing.T) {
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	cfg := updateDir(t, pub)
	setUpdateMsg(true, "x", "x")
	t.Cleanup(func() { setUpdateMsg(false, "", "") })
	a := &app{cfg: &shellConfig{path: cfg}}
	r := httptest.NewRequest("POST", "/api/update/upload", strings.NewReader(""))
	if err := a.uploadUpdate(r); err == nil || !strings.Contains(english(err), "already running") {
		t.Fatalf("%v", englishErr{err})
	}
}
