package main

import (
	"bufio"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// ctlListener: Steuer-Socket, der auf jede Verbindung reply schreibt; zählt die Verbindungen
func ctlListener(t *testing.T, sock, reply string) *atomic.Int32 {
	t.Helper()
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	var n atomic.Int32
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			n.Add(1)
			c.SetDeadline(time.Now().Add(3 * time.Second))
			bufio.NewReader(c).ReadString('\n')
			c.Write([]byte(reply))
			c.Close()
		}
	}()
	return &n
}

// Mit SENDSPIN_UID läuft sendspin-cli ohne root; root verbindet sich nur mit einem echten Socket dieses Benutzers,
// nie über einen Verweis oder mit einer Datei.
func TestSendspinCtlSockChecked(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "real.sock")
	n := ctlListener(t, real, "ok\nplayer_volume=5\n")
	link := filepath.Join(dir, "link.sock")
	os.Symlink(real, link)
	if _, err := ssQuery(link); err == nil || n.Load() != 0 {
		t.Fatalf("über einen Verweis verbunden (%v, %d)", err, n.Load())
	}
	file := filepath.Join(dir, "file.sock")
	os.WriteFile(file, nil, 0o600)
	if _, err := ssQuery(file); err == nil {
		t.Fatal("Datei angenommen")
	}
	old := sendspinUIDFn
	t.Cleanup(func() { sendspinUIDFn = old })
	sendspinUIDFn = func() int { return os.Geteuid() + 4242 } // Socket gehört nicht dem eingestellten Benutzer
	if _, err := ssQuery(real); err == nil || n.Load() != 0 {
		t.Fatalf("fremder Socket angenommen (%v)", err)
	}
	sendspinUIDFn = func() int { return 0 }
	if st, err := ssQuery(real); err != nil || st.vol != 5 {
		t.Fatalf("eigener Socket: %+v %v", st, err)
	}
}

// Eine übergroße oder unsinnige Antwort hält root weder auf noch füllt sie den Speicher.
func TestSendspinCtlReplyBounded(t *testing.T) {
	dir := t.TempDir()
	big := filepath.Join(dir, "big.sock")
	ctlListener(t, big, "ok\n"+strings.Repeat("x", 4<<20))
	start := time.Now()
	lines, err := ssCall(big, "status-kv")
	if time.Since(start) > 3*time.Second {
		t.Fatal("zu langsam")
	}
	total := 0
	for _, l := range lines {
		total += len(l)
	}
	if err == nil && total > 64<<10 {
		t.Fatalf("%d Bytes angenommen", total)
	}
	junk := filepath.Join(dir, "junk.sock")
	ctlListener(t, junk, "\x00\xff garbage\nplayer_volume=1\n")
	if _, err := ssQuery(junk); err == nil {
		t.Fatal("Antwort ohne ok angenommen")
	}
	// Der Befehls-Client (sendspin-cli im Client-Modus): Ausgabe begrenzt
	bin := filepath.Join(dir, "sendspin-cli")
	os.WriteFile(bin, []byte("#!/bin/sh\nhead -c 4000000 /dev/zero | tr '\\\\0' x\n"), 0o755)
	old, oldSock := sendspinCLI, sendspinSock
	sendspinCLI, sendspinSock = bin, big
	t.Cleanup(func() { sendspinCLI, sendspinSock = old, oldSock })
	if out, err := runSendspinCtl("status-kv"); err == nil || len(out) > 64<<10 {
		t.Fatalf("%d Bytes Ausgabe angenommen", len(out))
	}
}

// Der Befehls-Client läuft mit SENDSPIN_UID als derselbe Benutzer (root spricht nie selbst mit dessen Prozess) und
// aus der lesbaren Kopie des Programms.
func TestSendspinCtlDropsRoot(t *testing.T) {
	old := sendspinUIDFn
	t.Cleanup(func() { sendspinUIDFn = old })
	sendspinUIDFn = func() int { return 10952 }
	cmd := sendspinCtlCmd(t.Context(), "pair-token")
	c := cmd.SysProcAttr.Credential
	if c == nil || c.Uid != 10952 || c.Gid != 10952 || len(c.Groups) != 0 {
		t.Fatalf("Benutzer: %+v", c)
	}
	if cmd.Path != filepath.Join(runDir, "afterparty-players", "sendspin", "bin", "sendspin-cli") {
		t.Fatalf("Programm: %s", cmd.Path)
	}
	sendspinUIDFn = func() int { return 0 }
	if cmd = sendspinCtlCmd(t.Context(), "pair-token"); cmd.SysProcAttr != nil && cmd.SysProcAttr.Credential != nil {
		t.Fatal("ohne SENDSPIN_UID trotzdem ein anderer Benutzer")
	}
}

// Prüfen und Verbinden sind zwei Schritte (der Name ließe sich dazwischen tauschen): entscheidend ist, wer am anderen
// Ende des verbundenen Sockets sitzt (SO_PEERCRED). Ein anderer Benutzer dort wird abgewiesen, bevor etwas gesendet wird.
func TestSendspinCtlPeerChecked(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "c.sock")
	n := ctlListener(t, sock, "ok\nplayer_volume=7\n")
	if uid, err := peerUIDOf(sock); err != nil || uid != os.Geteuid() {
		t.Fatalf("SO_PEERCRED: %d %v", uid, err)
	}
	old := peerUID
	t.Cleanup(func() { peerUID = old })
	peerUID = func(*net.UnixConn) (int, error) { return os.Geteuid() + 4242, nil } // anderer Benutzer am Socket
	if _, err := ssQuery(sock); err == nil {
		t.Fatal("fremder Gegenüber angenommen")
	}
	peerUID = old
	if st, err := ssQuery(sock); err != nil || st.vol != 7 {
		t.Fatalf("eigener Gegenüber: %+v %v (%d Verbindungen)", st, err, n.Load())
	}
}

// peerUIDOf: Benutzer am anderen Ende (nur für den Test)
func peerUIDOf(sock string) (int, error) {
	c, err := net.Dial("unix", sock)
	if err != nil {
		return 0, err
	}
	defer c.Close()
	return peerUID(c.(*net.UnixConn))
}
