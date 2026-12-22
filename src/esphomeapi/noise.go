package esphomeapi

// Verschlüsselung der ESPHome-API: Noise_NNpsk0_25519_ChaChaPoly_SHA256 (Noise Protocol Framework, Revision 34) mit
// dem Prolog "NoiseAPIInit\x00\x00", hier nur die Seite des Antwortenden (Gerät). Muster NNpsk0:
//
//	-> psk, e
//	<- e, ee
//
// Der gemeinsame Schlüssel (32 Byte) ist das psk. Wer ihn nicht kennt, scheitert schon an der ersten Nachricht (das
// psk geht vor dem ersten Entschlüsseln in den Schlüssel ein). Danach verschlüsselt jede Seite mit ihrem eigenen
// Schlüssel und Zähler; ein Zählerüberlauf beendet die Verbindung.

import (
	"crypto/ecdh"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"io"

	"golang.org/x/crypto/chacha20poly1305"
)

const (
	noiseProtocol = "Noise_NNpsk0_25519_ChaChaPoly_SHA256"
	noisePrologue = "NoiseAPIInit\x00\x00"
	tagSize       = 16
)

var errNoise = errors.New("noise: invalid handshake or message")

type cipherState struct {
	k   [32]byte
	set bool
	n   uint64
}

func (c *cipherState) encrypt(ad, plain []byte) ([]byte, error) {
	if !c.set {
		return append([]byte(nil), plain...), nil
	}
	if c.n == ^uint64(0) {
		return nil, errNoise
	}
	aead, _ := chacha20poly1305.New(c.k[:])
	var nonce [12]byte
	binary.LittleEndian.PutUint64(nonce[4:], c.n)
	c.n++
	return aead.Seal(nil, nonce[:], plain, ad), nil
}

func (c *cipherState) decrypt(ad, ct []byte) ([]byte, error) {
	if !c.set {
		return append([]byte(nil), ct...), nil
	}
	if c.n == ^uint64(0) || len(ct) < tagSize {
		return nil, errNoise
	}
	aead, _ := chacha20poly1305.New(c.k[:])
	var nonce [12]byte
	binary.LittleEndian.PutUint64(nonce[4:], c.n)
	p, err := aead.Open(nil, nonce[:], ct, ad)
	if err != nil {
		return nil, errNoise
	}
	c.n++
	return p, nil
}

type symmetricState struct {
	cs cipherState
	ck [32]byte
	h  [32]byte
}

func newSymmetric() *symmetricState {
	s := &symmetricState{}
	s.h = sha256.Sum256([]byte(noiseProtocol)) // länger als 32 Byte: Hash des Namens
	s.ck = s.h
	s.mixHash([]byte(noisePrologue))
	return s
}

func (s *symmetricState) mixHash(data []byte) {
	h := sha256.New()
	h.Write(s.h[:])
	h.Write(data)
	copy(s.h[:], h.Sum(nil))
}

func hmacSHA(key, data []byte) []byte {
	m := hmac.New(sha256.New, key)
	m.Write(data)
	return m.Sum(nil)
}

// hkdf wie im Noise-Framework: bis zu drei Ausgaben zu je 32 Byte.
func hkdf(ck, ikm []byte, n int) [][]byte {
	temp := hmacSHA(ck, ikm)
	out := make([][]byte, 0, n)
	prev := []byte{}
	for i := 1; i <= n; i++ {
		prev = hmacSHA(temp, append(append([]byte(nil), prev...), byte(i)))
		out = append(out, prev)
	}
	return out
}

func (s *symmetricState) mixKey(ikm []byte) {
	o := hkdf(s.ck[:], ikm, 2)
	copy(s.ck[:], o[0])
	copy(s.cs.k[:], o[1])
	s.cs.set, s.cs.n = true, 0
}

func (s *symmetricState) mixKeyAndHash(ikm []byte) {
	o := hkdf(s.ck[:], ikm, 3)
	copy(s.ck[:], o[0])
	s.mixHash(o[1])
	copy(s.cs.k[:], o[2])
	s.cs.set, s.cs.n = true, 0
}

func (s *symmetricState) encryptAndHash(p []byte) ([]byte, error) {
	c, err := s.cs.encrypt(s.h[:], p)
	if err != nil {
		return nil, err
	}
	s.mixHash(c)
	return c, nil
}

func (s *symmetricState) decryptAndHash(c []byte) ([]byte, error) {
	p, err := s.cs.decrypt(s.h[:], c)
	if err != nil {
		return nil, err
	}
	s.mixHash(c)
	return p, nil
}

func (s *symmetricState) split() (c1, c2 *cipherState) {
	o := hkdf(s.ck[:], nil, 2)
	c1, c2 = &cipherState{set: true}, &cipherState{set: true}
	copy(c1.k[:], o[0])
	copy(c2.k[:], o[1])
	return
}

// noiseResponder: Handschlag des Geräts. respond liest die erste Nachricht des Clients und liefert die Antwort sowie
// die beiden Schlüssel (Empfangen, Senden).
type noiseResponder struct {
	psk  [32]byte
	rand io.Reader
}

func (r noiseResponder) respond(msg1 []byte) (reply []byte, recv, send *cipherState, err error) {
	s := newSymmetric()
	s.mixKeyAndHash(r.psk[:]) // psk
	if len(msg1) < 32+tagSize {
		return nil, nil, nil, errNoise
	}
	re := msg1[:32] // e des Clients
	s.mixHash(re)
	s.mixKey(re) // psk-Modus: e geht auch in den Schlüssel ein
	if _, err := s.decryptAndHash(msg1[32:]); err != nil {
		return nil, nil, nil, err
	}
	curve := ecdh.X25519()
	priv, err := curve.GenerateKey(r.rand)
	if err != nil {
		return nil, nil, nil, err
	}
	pub := priv.PublicKey().Bytes()
	s.mixHash(pub)
	s.mixKey(pub)
	remote, err := curve.NewPublicKey(re)
	if err != nil {
		return nil, nil, nil, errNoise
	}
	dh, err := priv.ECDH(remote)
	if err != nil {
		return nil, nil, nil, errNoise
	}
	s.mixKey(dh) // ee
	tag, err := s.encryptAndHash(nil)
	if err != nil {
		return nil, nil, nil, err
	}
	c1, c2 := s.split()
	return append(pub, tag...), c1, c2, nil
}

func newResponder(psk []byte) (noiseResponder, error) {
	if len(psk) != 32 {
		return noiseResponder{}, errors.New("noise: key must be 32 bytes long")
	}
	r := noiseResponder{rand: rand.Reader}
	copy(r.psk[:], psk)
	return r, nil
}
