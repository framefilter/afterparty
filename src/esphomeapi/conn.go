package esphomeapi

// Verbindung zu einem Client (Home Assistant): Rahmen mit Kennbyte 0x01 und 2 Byte Länge (Big Endian), zuerst der
// Gruß, dann der Noise-Handschlag, danach verschlüsselte Nachrichten (2 Byte Typ, 2 Byte Länge, Daten).
// Unverschlüsselt (Kennbyte 0x00, dann Länge und Typ als varint, Daten) geht es nur, solange das Gerät keinen Schlüssel
// hat (pairing.go); sonst antwortet es wie ESPHome mit einem Fehler und schließt.

import (
	"bufio"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/netip"
	"sync"
	"time"
)

const (
	handshakeTimeout = 10 * time.Second
	pingAfter        = 30 * time.Second // Home Assistant pingt nur, solange vom Gerät nichts kommt
	idleTimeout      = 90 * time.Second // ohne jede Nachricht so lange: Verbindung tot
	writeTimeout     = 5 * time.Second
	maxFrame         = 0xffff
)

var errClosed = errors.New("esphomeapi: connection closed")

// Conn: eine Verbindung. Send ist sicher für mehrere Goroutinen.
type Conn struct {
	nc     net.Conn
	r      *bufio.Reader
	wmu    sync.Mutex
	send   *cipherState
	recv   *cipherState
	closed bool
	plain  bool // unverschlüsselt
	paired bool // mit dem Schlüssel des Geräts verbunden; sonst nur zum Koppeln (pairingMessage)
	gen    int  // Schlüsselstand des Servers beim Verbinden

	Remote netip.Addr
	since  time.Time // accepted (Server.mu)
	mu     sync.Mutex
	subs   map[string]bool // abonniert: "states", "voice", ...
}

func newConn(nc net.Conn) *Conn {
	c := &Conn{nc: nc, r: bufio.NewReaderSize(nc, 4096), subs: map[string]bool{}}
	if ap, err := netip.ParseAddrPort(nc.RemoteAddr().String()); err == nil {
		c.Remote = ap.Addr().Unmap()
	}
	return c
}

// Paired: mit dem Schlüssel des Geräts verbunden (sonst nur zum Koppeln).
func (c *Conn) Paired() bool { return c.paired }

// Subscribed: hat der Client das Thema abonniert?
func (c *Conn) Subscribed(topic string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.subs[topic]
}

// Subscribe merkt sich ein Abo (on=false: beendet).
func (c *Conn) Subscribe(topic string, on bool) {
	c.mu.Lock()
	c.subs[topic] = on
	c.mu.Unlock()
}

func (c *Conn) readFrame() ([]byte, error) {
	var h [3]byte
	if _, err := io.ReadFull(c.r, h[:]); err != nil {
		return nil, err
	}
	if h[0] != 0x01 {
		return nil, errIndicator
	}
	n := int(binary.BigEndian.Uint16(h[1:]))
	b := make([]byte, n)
	if _, err := io.ReadFull(c.r, b); err != nil {
		return nil, err
	}
	return b, nil
}

var errIndicator = errors.New("esphomeapi: unencrypted client")

func (c *Conn) writeFrame(p []byte) error {
	if len(p) > maxFrame {
		return errors.New("esphomeapi: message too large")
	}
	b := make([]byte, 0, 3+len(p))
	b = append(b, 0x01, byte(len(p)>>8), byte(len(p)))
	return c.write(append(b, p...))
}

// handshake: Gruß des Clients (leerer Rahmen), eigener Gruß mit Name und MAC, dann Noise. Mit falschem Schlüssel
// erfährt der Client den Grund ("Handshake MAC failure"), wie bei ESPHome. r nil: noch kein Schlüssel; dann geht auch
// Klartext oder der Null-Schlüssel.
func (c *Conn) handshake(r *noiseResponder, name, mac string) error {
	c.nc.SetReadDeadline(time.Now().Add(handshakeTimeout))
	if r == nil {
		if b, err := c.r.Peek(1); err != nil {
			return err
		} else if b[0] == 0x00 {
			c.plain = true
			return nil
		}
		z, err := newResponder(make([]byte, 32))
		if err != nil {
			return err
		}
		r = &z
	}
	if _, err := c.readFrame(); err != nil {
		if errors.Is(err, errIndicator) {
			c.writeFrame([]byte("\x01Bad indicator byte"))
		}
		return err
	}
	hello := append([]byte{0x01}, name...)
	hello = append(append(append(hello, 0), mac...), 0)
	if err := c.writeFrame(hello); err != nil {
		return err
	}
	f, err := c.readFrame()
	if err != nil {
		return err
	}
	if len(f) == 0 || f[0] != 0x00 {
		c.writeFrame([]byte("\x01Bad handshake packet"))
		return errNoise
	}
	reply, recv, send, err := r.respond(f[1:])
	if err != nil {
		c.writeFrame([]byte("\x01Handshake MAC failure"))
		return err
	}
	c.recv, c.send = recv, send
	return c.writeFrame(append([]byte{0x00}, reply...))
}

// readMessage liest und entschlüsselt die nächste Nachricht: Typ und Daten.
func (c *Conn) readMessage(idle time.Duration) (uint16, []byte, error) {
	c.nc.SetReadDeadline(time.Now().Add(idle))
	if c.plain {
		return c.readPlain()
	}
	f, err := c.readFrame()
	if err != nil {
		return 0, nil, err
	}
	p, err := c.recv.decrypt(nil, f)
	if err != nil {
		return 0, nil, err
	}
	if len(p) < 4 || int(binary.BigEndian.Uint16(p[2:])) != len(p)-4 {
		return 0, nil, errNoise
	}
	return binary.BigEndian.Uint16(p), p[4:], nil
}

// readPlain: nächste unverschlüsselte Nachricht (vor dem Koppeln).
func (c *Conn) readPlain() (uint16, []byte, error) {
	if b, err := c.r.ReadByte(); err != nil {
		return 0, nil, err
	} else if b != 0x00 {
		return 0, nil, errPlainFrame
	}
	n, err := binary.ReadUvarint(c.r)
	if err != nil {
		return 0, nil, err
	}
	typ, err := binary.ReadUvarint(c.r)
	if err != nil {
		return 0, nil, err
	}
	if n > maxFrame || typ > 0xffff {
		return 0, nil, errPlainFrame
	}
	b := make([]byte, n)
	_, err = io.ReadFull(c.r, b)
	return uint16(typ), b, err
}

var errPlainFrame = errors.New("esphomeapi: broken frame")

func (c *Conn) write(b []byte) error {
	c.nc.SetWriteDeadline(time.Now().Add(writeTimeout))
	_, err := c.nc.Write(b)
	return err
}

// Send verschlüsselt (außer vor dem Koppeln) und schickt Nachrichten (in dieser Reihenfolge).
func (c *Conn) Send(msgs ...Message) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	if c.closed || c.send == nil && !c.plain {
		return errClosed
	}
	for _, m := range msgs {
		data := Marshal(m)
		if len(data) > maxFrame-4-tagSize {
			return errors.New("esphomeapi: message too large")
		}
		if c.plain {
			b := binary.AppendUvarint(binary.AppendUvarint([]byte{0}, uint64(len(data))), uint64(m.ID()))
			if err := c.write(append(b, data...)); err != nil {
				c.closeLocked()
				return err
			}
			continue
		}
		p := make([]byte, 4, 4+len(data))
		binary.BigEndian.PutUint16(p, m.ID())
		binary.BigEndian.PutUint16(p[2:], uint16(len(data)))
		ct, err := c.send.encrypt(nil, append(p, data...))
		if err != nil {
			return err
		}
		if err := c.writeFrame(ct); err != nil {
			c.closeLocked()
			return err
		}
	}
	return nil
}

// Close beendet die Verbindung.
func (c *Conn) Close() {
	c.wmu.Lock()
	c.closeLocked()
	c.wmu.Unlock()
}

func (c *Conn) closeLocked() {
	if !c.closed {
		c.closed = true
		c.nc.Close()
	}
}
