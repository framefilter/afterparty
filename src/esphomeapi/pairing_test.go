package esphomeapi

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"
)

// Koppeln wie jedes ESPHome-Gerät: Ohne Schlüssel nimmt der Lautsprecher Home Assistant ohne Schlüssel an, zeigt nur,
// was er ist, und lässt sich einen Schlüssel geben. Danach gilt nur noch dieser.

var zeroPSK = make([]byte, 32)

// plainClient: unverschlüsselte Verbindung (Kennbyte 0, Länge, Typ, Daten), wie Home Assistant ein neues Gerät zuerst
// anspricht.
type plainClient struct {
	nc net.Conn
	r  *bufio.Reader
}

func dialPlain(t *testing.T, addr string) *plainClient {
	t.Helper()
	nc, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { nc.Close() })
	return &plainClient{nc, bufio.NewReader(nc)}
}

func (c *plainClient) write(m Message) {
	d := Marshal(m)
	b := binary.AppendUvarint([]byte{0}, uint64(len(d)))
	c.nc.Write(append(binary.AppendUvarint(b, uint64(m.ID())), d...))
}

func (c *plainClient) read() (uint16, []byte, error) {
	c.nc.SetReadDeadline(time.Now().Add(3 * time.Second))
	if b, err := c.r.ReadByte(); err != nil || b != 0 {
		return 0, nil, errors.Join(errors.New("kein Klartext-Rahmen"), err)
	}
	n, err := binary.ReadUvarint(c.r)
	if err != nil {
		return 0, nil, err
	}
	typ, err := binary.ReadUvarint(c.r)
	if err != nil {
		return 0, nil, err
	}
	d := make([]byte, n)
	_, err = io.ReadFull(c.r, d)
	return uint16(typ), d, err
}

func (c *plainClient) expect(t *testing.T, typ uint16) []byte {
	t.Helper()
	got, d, err := c.read()
	if err != nil || got != typ {
		t.Fatalf("Typ %d statt %d: %v", got, typ, err)
	}
	return d
}

type savedKey struct {
	mu   sync.Mutex
	key  []byte
	n    int
	fail bool
}

func (k *savedKey) save(b []byte) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.fail {
		return errors.New("Speicher voll")
	}
	k.key, k.n = b, k.n+1
	return nil
}

func startPairing(t *testing.T, psk []byte) (*fakeDevice, *savedKey, string) {
	d, k := &fakeDevice{}, &savedKey{}
	s, err := NewServer("testlautsprecher", "020000000001", psk, d)
	if err != nil {
		t.Fatal(err)
	}
	s.SaveKey = k.save
	return d, k, serve(t, s)
}

func setKey(t *testing.T, c *Client, key string) bool {
	t.Helper()
	c.Send(&NoiseEncryptionSetKeyRequest{Key: []byte(key)})
	typ, b, err := c.Recv(3 * time.Second)
	if err != nil || typ != 125 {
		t.Fatalf("Typ %d: %v", typ, err)
	}
	var r NoiseEncryptionSetKeyResponse
	Unmarshal(b, &r)
	return r.Success
}

func dialOK(addr string, psk []byte) bool {
	c, err := Dial(addr, psk)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

func TestPairingWithNewHomeAssistant(t *testing.T) {
	d, k, addr := startPairing(t, nil)
	p := dialPlain(t, addr)
	p.write(&HelloRequest{ClientInfo: "Home Assistant", APIVersionMajor: 1, APIVersionMinor: 14})
	p.expect(t, 2)
	p.write(&DeviceInfoRequest{})
	var di DeviceInfoResponse
	Unmarshal(p.expect(t, 10), &di)
	if !di.APIEncryptionSupported || !di.APIEncryptionProvisionable || di.Name != "testlautsprecher" {
		t.Fatalf("%+v", di)
	}
	p.write(&ListEntitiesRequest{})
	p.expect(t, 17)
	p.expect(t, 19)

	z, err := Dial(addr, zeroPSK)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	if !setKey(t, z, base64.StdEncoding.EncodeToString(testPSK)) {
		t.Fatal("Schlüssel abgelehnt")
	}
	if !bytes.Equal(k.key, testPSK) || k.n != 1 {
		t.Fatalf("gespeichert: %x (%d-mal)", k.key, k.n)
	}
	p.expect(t, 5) // Verbindung von vor dem Schlüssel: getrennt
	if _, _, err := p.read(); err == nil {
		t.Fatal("Verbindung ohne Schlüssel lebt weiter")
	}
	if dialOK(addr, zeroPSK) {
		t.Fatal("gekoppelt, trotzdem ohne Schlüssel erreichbar")
	}
	q := dialPlain(t, addr)
	q.write(&HelloRequest{})
	if _, _, err := q.read(); err == nil {
		t.Fatal("gekoppelt, trotzdem Klartext angenommen")
	}
	c, err := Dial(addr, testPSK)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.Send(&DeviceInfoRequest{})
	_, b, _ := c.Recv(3 * time.Second)
	di = DeviceInfoResponse{}
	Unmarshal(b, &di)
	if di.APIEncryptionProvisionable || !di.APIEncryptionSupported {
		t.Fatalf("gekoppelt: %+v", di)
	}
	c.Send(&SwitchCommandRequest{Key: 7})
	c.Send(&PingRequest{})
	c.Recv(3 * time.Second)
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.got) != 1 {
		t.Fatalf("Befehl nach dem Koppeln: %+v", d.got)
	}
}

// Ältere Home-Assistant-Versionen geben den Schlüssel über die erste Verbindung.
func TestPairingOverFirstConnection(t *testing.T) {
	_, k, addr := startPairing(t, nil)
	p := dialPlain(t, addr)
	p.write(&NoiseEncryptionSetKeyRequest{Key: []byte(base64.StdEncoding.EncodeToString(testPSK))})
	var r NoiseEncryptionSetKeyResponse
	Unmarshal(p.expect(t, 125), &r)
	if !r.Success || !bytes.Equal(k.key, testPSK) || !dialOK(addr, testPSK) {
		t.Fatalf("%+v, gespeichert %x", r, k.key)
	}
}

// Vor dem Koppeln: weder Befehle noch Zustände, Stimme oder der Sendspin-Token.
func TestNothingButPairingWithoutKey(t *testing.T) {
	d, _, addr := startPairing(t, nil)
	p := dialPlain(t, addr)
	z, err := Dial(addr, zeroPSK)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	for _, m := range []Message{&SwitchCommandRequest{Key: 7}, &SubscribeStatesRequest{}, &SubscribeVoiceAssistantRequest{Subscribe: true}} {
		p.write(m)
		z.Send(m)
	}
	p.write(&PingRequest{})
	p.expect(t, 8)
	z.Send(&PingRequest{})
	if typ, _, err := z.Recv(3 * time.Second); typ != 8 {
		t.Fatalf("Typ %d: %v", typ, err)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.got) != 0 {
		t.Fatalf("ohne Schlüssel ausgeführt: %+v", d.got)
	}
}

func TestUnusableKeysAreRefused(t *testing.T) {
	_, k, addr := startPairing(t, nil)
	for _, key := range []string{"kein base64!", base64.StdEncoding.EncodeToString(testPSK[:16]), base64.StdEncoding.EncodeToString(zeroPSK)} {
		c, err := Dial(addr, zeroPSK)
		if err != nil {
			t.Fatal(err)
		}
		if setKey(t, c, key) {
			t.Errorf("angenommen: %q", key)
		}
		c.Close()
	}
	k.fail = true
	c, _ := Dial(addr, zeroPSK)
	defer c.Close()
	if setKey(t, c, base64.StdEncoding.EncodeToString(testPSK)) {
		t.Error("nicht gespeichert, trotzdem Erfolg gemeldet")
	}
	if k.n != 0 || !dialOK(addr, zeroPSK) {
		t.Error("nach abgelehnten Schlüsseln nicht mehr koppelbar")
	}
}

// Wird das Gerät in Home Assistant entfernt, nimmt es seinen Schlüssel zurück (leerer Schlüssel); danach lässt es sich
// neu hinzufügen.
func TestRemovedFromHomeAssistant(t *testing.T) {
	_, k, addr := startPairing(t, testPSK)
	c, err := Dial(addr, testPSK)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if !setKey(t, c, "") || k.n != 1 || k.key != nil {
		t.Fatalf("Schlüssel nicht zurückgenommen: %x (%d)", k.key, k.n)
	}
	if dialOK(addr, testPSK) || !dialOK(addr, zeroPSK) {
		t.Fatal("nicht wieder koppelbar")
	}
}

// Wer sich vor dem Koppeln verbunden hat, kann den Schlüssel danach nicht mehr ändern.
func TestEarlyConnectionCannotTakeOver(t *testing.T) {
	_, k, addr := startPairing(t, nil)
	early := dialPlain(t, addr)
	early.write(&PingRequest{})
	early.expect(t, 8)
	c, _ := Dial(addr, zeroPSK)
	defer c.Close()
	if !setKey(t, c, base64.StdEncoding.EncodeToString(testPSK)) {
		t.Fatal("Schlüssel abgelehnt")
	}
	early.write(&NoiseEncryptionSetKeyRequest{Key: []byte(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{9}, 32)))})
	for {
		typ, b, err := early.read()
		if err != nil {
			break
		}
		var r NoiseEncryptionSetKeyResponse
		if Unmarshal(b, &r); typ == 125 && r.Success {
			t.Fatal("übernommen")
		}
	}
	if !bytes.Equal(k.key, testPSK) || !dialOK(addr, testPSK) {
		t.Fatal("Schlüssel geändert")
	}
}

// Dasselbe mit aioesphomeapi, dem Client von Home Assistant, in der Reihenfolge der Integration.
func TestPairingWithAioesphomeapi(t *testing.T) {
	py := os.Getenv("ESPHOME_PY")
	if py == "" {
		t.Skip("ESPHOME_PY nicht gesetzt (tests/esphome/run.sh)")
	}
	_, k, addr := startPairing(t, nil)
	host, port, _ := net.SplitHostPort(addr)
	out, err := exec.Command(py, "../../tests/esphome/pairing_client.py", host, port, base64.StdEncoding.EncodeToString(testPSK)).CombinedOutput()
	t.Logf("%s", out)
	if err != nil || strings.Contains(string(out), "FEHLER") || k.key != nil {
		t.Fatalf("%v, Schlüssel am Ende %x", err, k.key)
	}
}
