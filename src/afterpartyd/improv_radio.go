package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"sync"
	"syscall"
	"time"
)

// Der Funk für improv.go: HCI-Befehle für das Ankündigen, der ATT-Kanal des Kernels für die Verbindung. Harmans BlueZ
// weiß davon nichts und läuft weiter.

const (
	afBluetooth      = 31
	hciAdvParams     = 0x2006
	hciAdvData       = 0x2008
	hciScanRsp       = 0x2009
	hciAdvEnable     = 0x200a
	hciRandomAddress = 0x2005
	hciReadLEHost    = 0x0c6c
	hciWriteLEHost   = 0x0c6d
)

// improvAddress: Bluetooth-Adresse, unter der Home Assistant dieses Gerät erwartet (aioesphomeapi,
// wifi_mac_to_bluetooth_mac: WLAN + 2 im letzten Byte). Nur dann öffnet es nach der Einrichtung von selbst "Hinzufügen".
func improvAddress(mac string) (a [6]byte, ok bool) {
	hw, err := net.ParseMAC(mac)
	if err != nil || len(hw) != 6 {
		return a, false
	}
	hw[5] += 2
	for i, b := range hw {
		a[5-i] = b
	}
	return a, true
}

// improvFallbackAddress: Ein Chip darf eine zufällige Adresse ohne die zwei obersten Bits ablehnen. Dann eine gültige;
// der Lautsprecher erscheint in Home Assistant trotzdem, nur öffnet sich "Hinzufügen" nicht von selbst.
func improvFallbackAddress(a [6]byte) [6]byte {
	a[5] |= 0xc0
	a[0] ^= 0x5a
	return a
}

func pad31(b []byte) []byte {
	return append([]byte{byte(len(b))}, append(b, make([]byte, 31-len(b))...)...)
}

func improvAdvData(state byte) []byte {
	d := []byte{2, 1, 0x06, 17, 0x07}
	d = append(d, improvUUID("0")...)
	return pad31(append(d, 9, 0x16, 0x77, 0x46, state, 0, 0, 0, 0, 0))
}

func improvScanRsp(name string) []byte {
	name = capBytes(name, 29)
	return pad31(append([]byte{byte(len(name) + 1), 0x09}, name...))
}

type leRadio struct {
	mu     sync.Mutex
	hci    int
	att    *os.File
	name   string
	addrs  [][6]byte
	host   []byte // Einstellung "LE Host" vor uns
	set    bool   // Adresse, Parameter und Name stehen im Chip
	closed bool
}

func openImprovRadio(mac, name string) (*leRadio, error) {
	a, ok := improvAddress(mac)
	if !ok {
		return nil, errors.New("Wi-Fi address unknown")
	}
	r := &leRadio{hci: -1, name: name, addrs: [][6]byte{a, improvFallbackAddress(a)}}
	var err error
	if r.hci, err = openHCI(); err != nil {
		return nil, fmt.Errorf("hci0: %w", err)
	}
	if r.host, err = r.cmd("read LE host support", hciReadLEHost); err == nil && len(r.host) < 2 {
		err = errors.New("read LE host support: short answer")
	}
	if err == nil {
		r.att, err = listenATT()
	}
	if err == nil {
		_, err = r.cmd("LE host support", hciWriteLEHost, 1, 0)
	}
	if err != nil {
		r.stop()
		return nil, err
	}
	return r, nil
}

func (r *leRadio) stop() {
	if r.closed {
		return
	}
	r.closed = true
	if r.att != nil {
		r.att.Close()
	}
	r.cmd("advertising off", hciAdvEnable, 0) // scheitert, wenn schon aus
	if len(r.host) >= 2 {
		if _, err := r.cmd("LE host support", hciWriteLEHost, r.host[0], r.host[1]); err != nil {
			logf("Setup over Bluetooth: %v", err)
		}
	}
	syscall.Close(r.hci)
}

// advertise: nach einer Verbindung stehen Adresse, Parameter und Name noch; dann nur wieder einschalten. Wer schon
// eingerichtet ist, zeigt sich nur und nimmt keine Verbindung an.
func (r *leRadio) advertise(state byte) error {
	if r.set && state != improvProvisioned {
		if err := r.enable(state); err == nil {
			return nil
		}
		r.set = false
	}
	var err error
	for _, a := range r.addrs {
		if err = r.setUp(a, state); err == nil {
			r.addrs, r.set = [][6]byte{a}, true
			return nil
		}
	}
	return err
}

func (r *leRadio) setUp(a [6]byte, state byte) error {
	r.cmd("advertising off", hciAdvEnable, 0) // scheitert, wenn schon aus
	if _, err := r.cmd("random address", hciRandomAddress, a[:]...); err != nil {
		return err
	}
	kind := byte(0) // verbindbar
	if state == improvProvisioned {
		kind = 2 // nur sichtbar, mit Namen
	}
	// alle 100 ms, von der zufälligen Adresse, auf allen drei Kanälen
	if _, err := r.cmd("advertising parameters", hciAdvParams, 0xa0, 0, 0xa0, 0, kind, 1, 0, 0, 0, 0, 0, 0, 0, 7, 0); err != nil {
		return err
	}
	if err := r.enable(state); err != nil {
		return err
	}
	_, err := r.cmd("scan response", hciScanRsp, improvScanRsp(r.name)...)
	return err
}

// enable: Dieser Kernel setzt nach dem Einschalten eigene Daten ein, darum kommen unsere danach.
func (r *leRadio) enable(state byte) error {
	if _, err := r.cmd("advertising on", hciAdvEnable, 1); err != nil {
		return err
	}
	time.Sleep(150 * time.Millisecond)
	_, err := r.cmd("advertising data", hciAdvData, improvAdvData(state)...)
	return err
}

func (r *leRadio) accept(d time.Duration) (io.ReadWriteCloser, error) {
	r.att.SetReadDeadline(time.Now().Add(d))
	rc, err := r.att.SyscallConn()
	if err != nil {
		return nil, err
	}
	var fd uintptr
	var e syscall.Errno
	err = rc.Read(func(l uintptr) bool {
		fd, e = btAccept(l)
		return e != syscall.EAGAIN && e != syscall.EINTR
	})
	switch {
	case errors.Is(err, os.ErrDeadlineExceeded):
		return nil, nil
	case err != nil:
		return nil, err
	case e == syscall.ECONNABORTED:
		return nil, nil
	case e != 0:
		return nil, fmt.Errorf("accept: %w", e)
	}
	return os.NewFile(fd, "att"), nil
}

// cmd schickt einen HCI-Befehl und liefert, was nach dem Status folgt.
func (r *leRadio) cmd(name string, op uint16, p ...byte) ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, err := syscall.Write(r.hci, append([]byte{1, byte(op), byte(op >> 8), byte(len(p))}, p...)); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	b := make([]byte, 260)
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); {
		n, err := syscall.Read(r.hci, b)
		if errors.Is(err, syscall.EINTR) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		if rest, status, ok := hciAnswer(b[:n], op); ok {
			if status != 0 {
				return nil, fmt.Errorf("%s: status 0x%02x", name, status)
			}
			return rest, nil
		}
	}
	return nil, fmt.Errorf("%s: no answer", name)
}

// hciAnswer: "Command Complete" zu diesem Befehl, oder "Command Status" mit einem Fehler.
func hciAnswer(b []byte, op uint16) (rest []byte, status byte, ok bool) {
	switch {
	case len(b) >= 7 && b[1] == 0x0e && binary.LittleEndian.Uint16(b[4:]) == op:
		return b[7:], b[6], true
	case len(b) >= 7 && b[1] == 0x0f && binary.LittleEndian.Uint16(b[5:]) == op && b[3] != 0:
		return nil, b[3], true
	}
	return nil, 0, false
}

func openHCI() (int, error) {
	fd, err := syscall.Socket(afBluetooth, syscall.SOCK_RAW|syscall.SOCK_CLOEXEC, 1)
	if err != nil {
		return -1, err
	}
	// Filter: nur Ereignisse "Command Complete" und "Command Status"
	f := make([]byte, 16)
	binary.NativeEndian.PutUint32(f, 1<<4)
	binary.NativeEndian.PutUint32(f[4:], 1<<0x0e|1<<0x0f)
	if err = syscall.SetsockoptString(fd, 0, 2, string(f)); err == nil {
		tv := syscall.NsecToTimeval(int64(2 * time.Second))
		err = syscall.SetsockoptTimeval(fd, syscall.SOL_SOCKET, syscall.SO_RCVTIMEO, &tv)
	}
	if err == nil {
		err = btBind(fd, []byte{afBluetooth, 0, 0, 0, 0, 0})
	}
	if err != nil {
		syscall.Close(fd)
		return -1, err
	}
	return fd, nil
}

func listenATT() (*os.File, error) {
	fd, err := syscall.Socket(afBluetooth, syscall.SOCK_SEQPACKET|syscall.SOCK_CLOEXEC|syscall.SOCK_NONBLOCK, 0)
	if err != nil {
		return nil, fmt.Errorf("ATT channel: %w", err)
	}
	sa := make([]byte, 14) // Familie, PSM 0, jede Adresse, CID 4 (ATT), LE
	sa[0], sa[10], sa[12] = afBluetooth, 4, 1
	if err = btBind(fd, sa); err == nil {
		err = syscall.Listen(fd, 1)
	}
	if err != nil {
		syscall.Close(fd)
		return nil, fmt.Errorf("ATT channel: %w", err)
	}
	return os.NewFile(uintptr(fd), "att-listen"), nil
}
