package main

// Kleiner ATT/GATT-Server mit dem Dienst "Improv" (improv-wifi.com): So richtet Home Assistant das WLAN eines neuen
// Geräts über Bluetooth ein, wie beim Home Assistant Voice PE. Nur das Protokoll; Funk und WLAN in improv_radio.go und
// improv_join.go. BlueZ des Herstellers kann kein GATT, der Kernel aber den ATT-Kanal.

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"strings"
	"sync"
)

const attMTU = 23 // mehr sendet der feste LE-Kanal dieses Kernels nicht

type gattAttr struct {
	typ    []byte // UUID, 2 oder 16 Byte, niederwertiges zuerst
	val    []byte
	end    uint16 // Dienste: letztes Handle
	read   bool
	write  bool
	isCCC  bool
	of     uint16 // CCC: Handle des Werts, zu dem es gehört
	notify bool   // CCC: Benachrichtigungen an
}

type gattServer struct {
	mu    sync.Mutex
	out   func([]byte) error
	logf  func(string, ...any)
	a     []gattAttr // Handle = Index+1
	hs    map[string]uint16
	prep  []byte
	prepH uint16
	cmd   []byte
	join  func(ssid, pass string) error
	auth  *improvAuth
	done  bool // Verbindung zu: nichts mehr senden
}

func le16(v uint16) []byte { return binary.LittleEndian.AppendUint16(nil, v) }

func uuid128(s string) []byte {
	b, _ := hex.DecodeString(strings.ReplaceAll(s, "-", ""))
	for i, j := 0, len(b)-1; i < j; i, j = i+1, j-1 {
		b[i], b[j] = b[j], b[i]
	}
	return b
}

func improvUUID(n string) []byte { return uuid128("00467768-6228-2272-4663-27747826800" + n) }

// Zustände und Fehler von Improv
const (
	improvAwaiting        = 1 // wartet auf einen Tastendruck
	improvAuthorized      = 2
	improvProvisioning    = 3
	improvProvisioned     = 4
	improvBadCommand      = 1
	improvUnknownCommand  = 2
	improvUnableToConnect = 3
	improvNotAuthorized   = 4
)

const (
	pRead   = 0x02
	pWriteN = 0x04
	pWrite  = 0x08
	pNotify = 0x10
)

func newGATT(name string, out func([]byte) error, join func(ssid, pass string) error, auth *improvAuth, logf func(string, ...any)) *gattServer {
	s := &gattServer{out: out, logf: logf, hs: map[string]uint16{}, join: join, auth: auth}
	svc := func(uuid []byte) int {
		s.a = append(s.a, gattAttr{typ: le16(0x2800), val: uuid, read: true})
		return len(s.a) - 1
	}
	char := func(key string, uuid []byte, props byte, val []byte) {
		h := uint16(len(s.a) + 2)
		s.a = append(s.a, gattAttr{typ: le16(0x2803), val: append(append([]byte{props}, le16(h)...), uuid...), read: true})
		s.a = append(s.a, gattAttr{typ: uuid, val: val, read: props&pRead != 0, write: props&(pWrite|pWriteN) != 0})
		s.hs[key] = h
		if props&pNotify != 0 {
			s.a = append(s.a, gattAttr{typ: le16(0x2902), val: []byte{0, 0}, read: true, write: true, isCCC: true, of: h})
		}
	}
	i := svc(le16(0x1800))
	char("name", le16(0x2a00), pRead, []byte(name))
	char("appearance", le16(0x2a01), pRead, []byte{0, 0})
	s.a[i].end = uint16(len(s.a))
	i = svc(le16(0x1801))
	s.a[i].end = uint16(len(s.a))
	i = svc(improvUUID("0"))
	char("state", improvUUID("1"), pRead|pNotify, []byte{auth.state()})
	char("error", improvUUID("2"), pRead|pNotify, []byte{0})
	char("cmd", improvUUID("3"), pWrite|pWriteN, nil)
	char("result", improvUUID("4"), pRead|pNotify, nil)
	char("caps", improvUUID("5"), pRead, []byte{0}) // nichts Zusätzliches
	s.a[i].end = uint16(len(s.a))
	return s
}

func (s *gattServer) at(h uint16) *gattAttr {
	if h == 0 || int(h) > len(s.a) {
		return nil
	}
	return &s.a[h-1]
}

func attErr(op byte, h uint16, code byte) []byte { return []byte{1, op, byte(h), byte(h >> 8), code} }

func clipBytes(b []byte, n int) []byte { return b[:min(len(b), n)] }

// ATT-Fehler
const (
	attInvalidHandle = 0x01
	attNoRead        = 0x02
	attNoWrite       = 0x03
	attInvalidPDU    = 0x04
	attNotSupported  = 0x06
	attBadOffset     = 0x07
	attNotFound      = 0x0a
	attBadLength     = 0x0d
	attBadGroup      = 0x10
)

// attOps: Anfragen mit ihrer Mindestlänge. h ist das erste Handle der Anfrage.
var attOps = map[byte]struct {
	min int
	do  func(s *gattServer, p []byte, h uint16) []byte
}{
	0x02: {3, func(*gattServer, []byte, uint16) []byte { return append([]byte{0x03}, le16(attMTU)...) }},
	0x04: {5, (*gattServer).findInfo},
	0x06: {7, (*gattServer).findService},
	0x08: {7, (*gattServer).readByType},
	0x10: {7, (*gattServer).readByType},
	0x0a: {3, (*gattServer).readValue},
	0x0c: {5, (*gattServer).readValue},
	0x12: {3, (*gattServer).writeRequest},
	0x52: {3, func(s *gattServer, p []byte, h uint16) []byte { s.write(h, p[3:]); return nil }},
	0x16: {5, (*gattServer).prepareWrite},
}

// handle beantwortet eine PDU (nil: keine Antwort).
func (s *gattServer) handle(p []byte) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(p) == 0 {
		return nil
	}
	if p[0] == 0x18 && len(p) >= 2 {
		return s.executeWrite(p[1] == 1)
	}
	op, known := attOps[p[0]]
	switch {
	case known && len(p) >= op.min:
		return op.do(s, p, binary.LittleEndian.Uint16(p[1:]))
	case p[0]&0x40 != 0 || p[0] == 0x1e:
		return nil // Kommandos und Bestätigungen bekommen keine Antwort
	case known || p[0] == 0x18:
		return attErr(p[0], 0, attInvalidPDU)
	}
	return attErr(p[0], 0, attNotSupported)
}

// inRange ruft f für jedes Attribut des angefragten Bereichs auf, bis es false liefert. false: Bereich ungültig.
func (s *gattServer) inRange(p []byte, h uint16, f func(uint16, *gattAttr) bool) bool {
	end := binary.LittleEndian.Uint16(p[3:])
	if h == 0 || h > end {
		return false
	}
	for a := h; a <= end && s.at(a) != nil && f(a, s.at(a)); a++ {
	}
	return true
}

func (s *gattServer) findInfo(p []byte, h uint16) []byte {
	r := []byte{0x05, 0}
	ok := s.inRange(p, h, func(a uint16, x *gattAttr) bool {
		f := byte(1) // 1: kurze UUIDs, 2: lange; nicht gemischt
		if len(x.typ) == 16 {
			f = 2
		}
		if r[1] == 0 {
			r[1] = f
		}
		if r[1] != f || len(r)+2+len(x.typ) > attMTU {
			return false
		}
		r = append(append(r, le16(a)...), x.typ...)
		return true
	})
	return attList(p[0], h, ok, len(r) > 2, r)
}

// findService: Find By Type Value, nur für Dienste sinnvoll.
func (s *gattServer) findService(p []byte, h uint16) []byte {
	r := []byte{0x07}
	ok := s.inRange(p, h, func(a uint16, x *gattAttr) bool {
		if x.end != 0 && bytes.Equal(x.typ, p[5:7]) && bytes.Equal(x.val, p[7:]) && len(r)+4 <= attMTU {
			r = append(append(r, le16(a)...), le16(x.end)...)
		}
		return true
	})
	return attList(p[0], h, ok, len(r) > 1, r)
}

// readByType: auch Read By Group Type (0x10), das zu jedem Dienst sein letztes Handle nennt.
func (s *gattServer) readByType(p []byte, h uint16) []byte {
	group := p[0] == 0x10
	r := []byte{p[0] + 1, 0}
	service := bytes.Equal(p[5:], le16(0x2800))
	ok := s.inRange(p, h, func(a uint16, x *gattAttr) bool {
		if !bytes.Equal(x.typ, p[5:]) || !x.read {
			return true
		}
		it := le16(a)
		if group {
			it = append(it, le16(x.end)...)
		}
		it = clipBytes(append(it, x.val...), attMTU-2)
		if r[1] == 0 {
			r[1] = byte(len(it))
		}
		if int(r[1]) != len(it) || len(r)+len(it) > attMTU {
			return false
		}
		r = append(r, it...)
		return true
	})
	if ok && group && !service {
		return attErr(p[0], h, attBadGroup)
	}
	return attList(p[0], h, ok, r[1] != 0, r)
}

// attList: Antwort auf eine Anfrage über einen Bereich.
func attList(op byte, h uint16, valid, found bool, r []byte) []byte {
	switch {
	case !valid:
		return attErr(op, h, attInvalidHandle)
	case !found:
		return attErr(op, h, attNotFound)
	}
	return r
}

// readValue: Read und Read Blob (0x0c, ab einer Stelle).
func (s *gattServer) readValue(p []byte, h uint16) []byte {
	x, off := s.at(h), 0
	if p[0] == 0x0c {
		off = int(binary.LittleEndian.Uint16(p[3:]))
	}
	switch {
	case x == nil:
		return attErr(p[0], h, attInvalidHandle)
	case !x.read:
		return attErr(p[0], h, attNoRead)
	case off > len(x.val):
		return attErr(p[0], h, attBadOffset)
	}
	return append([]byte{p[0] + 1}, clipBytes(x.val[off:], attMTU-1)...)
}

func (s *gattServer) writeRequest(p []byte, h uint16) []byte {
	if c := s.write(h, p[3:]); c != 0 {
		return attErr(p[0], h, c)
	}
	return []byte{0x13}
}

func (s *gattServer) prepareWrite(p []byte, h uint16) []byte {
	if x := s.at(h); x == nil || !x.write {
		return attErr(p[0], h, attNoWrite)
	}
	if h != s.prepH {
		s.prep, s.prepH = nil, h
	}
	if int(binary.LittleEndian.Uint16(p[3:])) != len(s.prep) || len(s.prep)+len(p) > 512 {
		return attErr(p[0], h, attBadOffset)
	}
	s.prep = append(s.prep, p[5:]...)
	return append([]byte{0x17}, p[1:]...)
}

func (s *gattServer) executeWrite(commit bool) []byte {
	b, h := s.prep, s.prepH
	s.prep, s.prepH = nil, 0
	if commit && len(b) > 0 {
		if c := s.write(h, b); c != 0 {
			return attErr(0x18, h, c)
		}
	}
	return []byte{0x19}
}

func (s *gattServer) write(h uint16, v []byte) byte {
	x := s.at(h)
	if x == nil {
		return attInvalidHandle
	}
	if !x.write {
		return attNoWrite
	}
	if x.isCCC {
		if len(v) != 2 {
			return attBadLength
		}
		x.val = bytes.Clone(v)
		x.notify = v[0]&1 != 0
		s.logf("notifications for handle %d: %v", x.of, x.notify)
		return 0
	}
	// Befehl, oft in Stücken: Nummer, Länge, Daten, Prüfsumme
	s.cmd = append(s.cmd, v...)
	if len(s.cmd) >= 2 && len(s.cmd) >= int(s.cmd[1])+3 {
		c := s.cmd[:int(s.cmd[1])+3]
		s.cmd = nil
		go s.rpc(bytes.Clone(c))
	} else if len(s.cmd) > 300 {
		s.cmd = nil
	}
	return 0
}

// set ändert einen Wert und meldet ihn, wenn der Client das bestellt hat.
func (s *gattServer) set(key string, v []byte) {
	s.mu.Lock()
	h := s.hs[key]
	s.a[h-1].val = v
	on := false
	for _, x := range s.a {
		on = on || x.isCCC && x.of == h && x.notify
	}
	out := s.out
	on = on && !s.done
	s.mu.Unlock()
	if on && out != nil {
		if err := out(append(append([]byte{0x1b}, le16(h)...), clipBytes(v, attMTU-3)...)); err != nil {
			s.logf("notify %s: %v", key, err)
		}
	}
}

// refresh meldet eine neue oder abgelaufene Freigabe. true: die Verbindung wartet auf einen Tastendruck.
func (s *gattServer) refresh() bool {
	s.mu.Lock()
	cur, want := s.a[s.hs["state"]-1].val[0], s.auth.state()
	s.mu.Unlock()
	if cur > improvAuthorized { // Beitritt läuft oder gelungen
		return false
	}
	if cur != want {
		s.set("state", []byte{want})
	}
	return want == improvAwaiting
}

func (s *gattServer) close() {
	s.mu.Lock()
	s.done = true
	s.mu.Unlock()
}

// rpc führt einen Befehl aus. Name und Passwort des WLANs stehen nie im Protokoll.
func (s *gattServer) rpc(c []byte) {
	sum := byte(0)
	for _, b := range c[:len(c)-1] {
		sum += b
	}
	if sum != c[len(c)-1] {
		s.set("error", []byte{improvBadCommand})
		return
	}
	s.set("error", []byte{0})
	if c[0] != 1 {
		s.set("error", []byte{improvUnknownCommand})
		return
	}
	ssid, pass, ok := wifiSettings(c[2 : len(c)-1])
	if !ok {
		s.set("error", []byte{improvBadCommand})
		return
	}
	if !s.auth.ok() {
		s.set("error", []byte{improvNotAuthorized})
		return
	}
	s.set("state", []byte{improvProvisioning})
	if err := s.join(ssid, pass); err != nil {
		s.logf("Setup over Bluetooth: %v", err)
		s.auth.press() // gleich noch einmal versuchen dürfen
		s.set("error", []byte{improvUnableToConnect})
		s.set("state", []byte{improvAuthorized})
		return
	}
	s.set("state", []byte{improvProvisioned})
	s.set("result", []byte{1, 0, 1}) // Befehl 1, keine Adresse zum Öffnen
}

// wifiSettings: Länge, Name, Länge, Passwort.
func wifiSettings(d []byte) (ssid, pass string, ok bool) {
	if len(d) < 2 || int(d[0])+2 > len(d) {
		return "", "", false
	}
	n := int(d[0])
	if n == 0 || n+2+int(d[1+n]) != len(d) {
		return "", "", false
	}
	return string(d[1 : 1+n]), string(d[2+n:]), true
}
