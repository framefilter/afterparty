package esphomeapi

// Client: Gegenstück für Tests und Diagnose (Seite des Initiators im Noise-Handschlag). Home Assistant nutzt
// aioesphomeapi; dieser Client prüft das Gerät ohne Python.

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"sync"
	"time"
)

type Client struct {
	nc         net.Conn
	wmu        sync.Mutex
	send, recv *cipherState
	Hello      []byte // Gruß des Geräts (Protokoll, Name, MAC)
}

// Dial verbindet sich und führt den Handschlag aus; ein abgewiesener Schlüssel liefert den Grund des Geräts.
func Dial(addr string, psk []byte) (*Client, error) {
	nc, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		return nil, err
	}
	c := &Client{nc: nc}
	if err := c.handshake(psk); err != nil {
		nc.Close()
		return nil, err
	}
	return c, nil
}

func (c *Client) handshake(psk []byte) error {
	c.nc.SetDeadline(time.Now().Add(5 * time.Second))
	defer c.nc.SetDeadline(time.Time{})
	s := newSymmetric()
	s.mixKeyAndHash(psk)
	priv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	pub := priv.PublicKey().Bytes()
	s.mixHash(pub)
	s.mixKey(pub)
	tag, _ := s.encryptAndHash(nil)
	msg1 := append(append([]byte{0}, pub...), tag...)
	c.nc.Write([]byte{1, 0, 0})
	c.nc.Write(append([]byte{1, 0, byte(len(msg1))}, msg1...))
	if c.Hello, err = c.frame(); err != nil {
		return err
	}
	f, err := c.frame()
	if err != nil {
		return err
	}
	if len(f) < 33+tagSize || f[0] != 0 {
		return errors.New(string(f))
	}
	re := f[1:33]
	s.mixHash(re)
	s.mixKey(re)
	remote, err := ecdh.X25519().NewPublicKey(re)
	if err != nil {
		return err
	}
	dh, err := priv.ECDH(remote)
	if err != nil {
		return err
	}
	s.mixKey(dh)
	if _, err := s.decryptAndHash(f[33:]); err != nil {
		return err
	}
	c.send, c.recv = s.split()
	return nil
}

func (c *Client) frame() ([]byte, error) {
	var h [3]byte
	if _, err := io.ReadFull(c.nc, h[:]); err != nil {
		return nil, err
	}
	b := make([]byte, binary.BigEndian.Uint16(h[1:]))
	_, err := io.ReadFull(c.nc, b)
	return b, err
}

// Send schickt eine Nachricht.
func (c *Client) Send(m Message) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	d := Marshal(m)
	p := binary.BigEndian.AppendUint16(binary.BigEndian.AppendUint16(nil, m.ID()), uint16(len(d)))
	ct, err := c.send.encrypt(nil, append(p, d...))
	if err != nil {
		return err
	}
	_, err = c.nc.Write(append([]byte{1, byte(len(ct) >> 8), byte(len(ct))}, ct...))
	return err
}

// Recv liest die nächste Nachricht (Typ und Daten), höchstens bis timeout.
func (c *Client) Recv(timeout time.Duration) (uint16, []byte, error) {
	c.nc.SetReadDeadline(time.Now().Add(timeout))
	f, err := c.frame()
	if err != nil {
		return 0, nil, err
	}
	p, err := c.recv.decrypt(nil, f)
	if err != nil {
		return 0, nil, err
	}
	if len(p) < 4 {
		return 0, nil, errNoise
	}
	return binary.BigEndian.Uint16(p), p[4:], nil
}

// Close trennt.
func (c *Client) Close() { c.nc.Close() }
