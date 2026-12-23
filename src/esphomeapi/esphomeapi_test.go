package esphomeapi

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"net/netip"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestPBRoundTrip(t *testing.T) {
	in := &ListEntitiesMediaPlayerResponse{ObjectID: "lautsprecher", Key: 0xdeadbeef, Name: "Lautsprecher",
		SupportsPause: true, FeatureFlags: MediaFeatureVolumeSet | MediaFeatureAnnounce,
		SupportedFormats: []MediaPlayerSupportedFormat{{Format: "flac", SampleRate: 48000, NumChannels: 2},
			{Format: "flac", SampleRate: 48000, NumChannels: 1, Purpose: FormatPurposeAnnouncement}}}
	out := &ListEntitiesMediaPlayerResponse{}
	if err := Unmarshal(Marshal(in), out); err != nil || !reflect.DeepEqual(in, out) {
		t.Fatalf("%v\n%+v\n%+v", err, in, out)
	}
	l := &ListEntitiesLightResponse{Key: 1, SupportedColorModes: []uint32{ColorModeRGB, ColorModeBrightness},
		Effects: []string{"a", "b"}}
	l2 := &ListEntitiesLightResponse{}
	if err := Unmarshal(Marshal(l), l2); err != nil || !reflect.DeepEqual(l, l2) {
		t.Fatalf("%v %+v", err, l2)
	}
	ev := &ListEntitiesEventResponse{ObjectID: "button_mic", Key: 2, Name: "Mic button", DeviceClass: "button",
		EventTypes: []string{"short", "long"}}
	ev2 := &ListEntitiesEventResponse{}
	if err := Unmarshal(Marshal(ev), ev2); err != nil || !reflect.DeepEqual(ev, ev2) || ev.ID() != 107 || (EventResponse{}).ID() != 108 {
		t.Fatalf("%v %+v", err, ev2)
	}
	// Felder, wie sie protobuf in Python schreibt: fixed32-Schlüssel, float, negatives int32, Liste einzeln
	raw := []byte{0x0d, 1, 0, 0, 0, 0x15, 0, 0, 0x80, 0x3f, 0x38, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x01}
	var s struct {
		Key   uint32  `pb:"1,fixed"`
		Value float32 `pb:"2"`
		Acc   int32   `pb:"7"`
	}
	if err := Unmarshal(raw, &s); err != nil || s.Key != 1 || s.Value != 1 || s.Acc != -1 {
		t.Fatalf("%v %+v", err, s)
	}
	if !bytes.Equal(Marshal(&s), raw) {
		t.Fatalf("% x", Marshal(&s))
	}
}

func TestPBRejectsGarbage(t *testing.T) {
	for _, b := range [][]byte{{0x0a, 0x05, 1}, {0x08}, {0x80}, {0x0d, 1, 2}, {0x07}, {0x00, 1}} {
		if err := Unmarshal(b, &HelloRequest{}); err == nil {
			t.Errorf("% x angenommen", b)
		}
	}
}

func FuzzUnmarshal(f *testing.F) {
	f.Add(Marshal(&VoiceAssistantEventResponse{EventType: 4, Data: []VoiceAssistantEventData{{"text", "hallo"}}}))
	f.Add(Marshal(&LightCommandRequest{Key: 3, HasRGB: true, Red: 0.5, HasEffect: true, Effect: "x"}))
	f.Fuzz(func(t *testing.T, b []byte) {
		for _, mk := range incoming {
			m := mk()
			if Unmarshal(b, m) == nil {
				Marshal(m)
			}
		}
	})
}

// --- Client für die Tests ---

type testClient struct {
	*Client
	hello []byte
}

func dialTest(t *testing.T, addr string, psk []byte) (*testClient, error) {
	c, err := Dial(addr, psk)
	if err != nil {
		return nil, err
	}
	t.Cleanup(c.Close)
	return &testClient{Client: c, hello: c.Hello}, nil
}

func (c *testClient) write(m Message) { c.Send(m) }

func (c *testClient) read(t *testing.T) (uint16, []byte) {
	t.Helper()
	typ, b, err := c.Recv(5 * time.Second)
	if err != nil {
		t.Fatal(err)
	}
	return typ, b
}

// --- Gerät für die Tests ---

type fakeDevice struct {
	mu     sync.Mutex
	got    []Message
	closed int
}

func (d *fakeDevice) DeviceInfo() DeviceInfoResponse {
	return DeviceInfoResponse{Name: "testlautsprecher", MACAddress: "02:00:00:00:00:01", Model: "Test"}
}
func (d *fakeDevice) Entities() []Message {
	return []Message{&ListEntitiesSwitchResponse{ObjectID: "mikrofon", Key: 7, Name: "Mikrofon"}}
}
func (d *fakeDevice) States() []Message { return []Message{&SwitchStateResponse{Key: 7, State: true}} }
func (d *fakeDevice) Handle(c *Conn, m Message) {
	d.mu.Lock()
	d.got = append(d.got, m)
	d.mu.Unlock()
}
func (d *fakeDevice) Closed(*Conn) { d.mu.Lock(); d.closed++; d.mu.Unlock() }

// testLog: Protokoll eines Testservers über out (t.Logf), aber nur bis zum Aufräumen des Tests. Die Verbindungen enden
// danach in eigenen Goroutinen; deren Protokoll fällt weg. Das Aufräumen wartet auf eine laufende Ausgabe (mu).
func testLog(t testing.TB, out func(string, ...any)) func(string, ...any) {
	var mu sync.Mutex
	done := false
	t.Cleanup(func() { mu.Lock(); done = true; mu.Unlock() })
	return func(f string, a ...any) {
		mu.Lock()
		defer mu.Unlock()
		if !done {
			out(f, a...)
		}
	}
}

func startServer(t *testing.T, psk []byte, allow func(netip.Addr) bool) (*Server, *fakeDevice, string) {
	d := &fakeDevice{}
	s, err := NewServer("testlautsprecher", "020000000001", psk, d)
	if err != nil {
		t.Fatal(err)
	}
	s.Allow = allow
	s.Logf = testLog(t, t.Logf)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close(); s.CloseAll() })
	go s.Serve(ln)
	return s, d, ln.Addr().String()
}

// serve: s auf einem freien Port, bis zum Ende des Tests.
func serve(t *testing.T, s *Server) string {
	s.Logf = testLog(t, t.Logf)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close(); s.CloseAll() })
	go s.Serve(ln)
	return ln.Addr().String()
}

var testPSK = bytes.Repeat([]byte{0x42}, 32)

func TestHandshakeAndMessages(t *testing.T) {
	_, d, addr := startServer(t, testPSK, nil)
	c, err := dialTest(t, addr, testPSK)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(c.hello, []byte("\x01testlautsprecher\x00020000000001\x00")) {
		t.Fatalf("Gruß %q", c.hello)
	}
	c.write(&HelloRequest{ClientInfo: "test", APIVersionMajor: 1, APIVersionMinor: 10})
	if typ, b := c.read(t); typ != 2 {
		t.Fatalf("Typ %d", typ)
	} else {
		var h HelloResponse
		Unmarshal(b, &h)
		if h.APIVersionMajor != 1 || h.Name != "testlautsprecher" {
			t.Fatalf("%+v", h)
		}
	}
	c.write(&DeviceInfoRequest{})
	if typ, b := c.read(t); typ != 10 {
		t.Fatalf("Typ %d", typ)
	} else {
		var di DeviceInfoResponse
		Unmarshal(b, &di)
		if !di.APIEncryptionSupported || di.Name != "testlautsprecher" {
			t.Fatalf("%+v", di)
		}
	}
	c.write(&ListEntitiesRequest{})
	if typ, _ := c.read(t); typ != 17 {
		t.Fatalf("Typ %d", typ)
	}
	if typ, _ := c.read(t); typ != 19 {
		t.Fatalf("Typ %d", typ)
	}
	c.write(&SwitchCommandRequest{Key: 7, State: false})
	c.write(&PingRequest{})
	if typ, _ := c.read(t); typ != 8 {
		t.Fatalf("Typ %d", typ)
	}
	d.mu.Lock()
	got := d.got
	d.mu.Unlock()
	if len(got) != 1 || *got[0].(*SwitchCommandRequest) != (SwitchCommandRequest{Key: 7}) {
		t.Fatalf("%+v", got)
	}
}

// Falscher Schlüssel: Handschlag scheitert mit dem Grund wie bei ESPHome; unverschlüsselt: abgewiesen; nicht
// erlaubte Adresse: sofort geschlossen.
func TestRefusals(t *testing.T) {
	_, _, addr := startServer(t, testPSK, nil)
	if _, err := dialTest(t, addr, bytes.Repeat([]byte{1}, 32)); err == nil || !strings.Contains(err.Error(), "Handshake MAC failure") {
		t.Fatalf("falscher Schlüssel: %v", err)
	}
	nc, _ := net.Dial("tcp", addr)
	defer nc.Close()
	nc.SetDeadline(time.Now().Add(3 * time.Second))
	nc.Write([]byte{0x00, 0x05, 0x01}) // Klartext-Rahmen (Hello)
	b, _ := io.ReadAll(nc)
	if !bytes.Contains(b, []byte("Bad indicator byte")) {
		t.Fatalf("Klartext: %q", b)
	}
	_, _, addr2 := startServer(t, testPSK, func(netip.Addr) bool { return false })
	if _, err := dialTest(t, addr2, testPSK); err == nil {
		t.Fatal("nicht erlaubte Adresse angenommen")
	}
}

func TestBroadcastOnlyToSubscribers(t *testing.T) {
	s, _, addr := startServer(t, testPSK, nil)
	a, _ := dialTest(t, addr, testPSK)
	b, _ := dialTest(t, addr, testPSK)
	a.write(&SubscribeStatesRequest{})
	if typ, _ := a.read(t); typ != 26 {
		t.Fatalf("Typ %d", typ)
	}
	b.write(&PingRequest{})
	b.read(t)
	s.Broadcast("states", &SwitchStateResponse{Key: 7, State: false})
	if typ, _ := a.read(t); typ != 26 {
		t.Fatalf("Typ %d", typ)
	}
	b.write(&PingRequest{})
	if typ, _ := b.read(t); typ != 8 {
		t.Fatalf("nicht abonniert, trotzdem Zustand: %d", typ)
	}
}

// Protokoll der Testserver: Verbindungen enden nach dem Test (CloseAll schließt keine, die noch im Handschlag steckt,
// und das Ende wird erst danach protokolliert). t.Logf aus einer Goroutine nach dem Ende des Tests ist unter -race ein
// Wettlauf mit dem Test-Framework; testLog leitet darum nur bis zum Aufräumen weiter.
func TestTestLogStopsAtCleanup(t *testing.T) {
	var mu sync.Mutex
	var got []string
	rec := func(f string, a ...any) { mu.Lock(); got = append(got, fmt.Sprintf(f, a...)); mu.Unlock() }
	var lg func(string, ...any)
	t.Run("inner", func(t *testing.T) {
		lg = testLog(t, rec)
		lg("während %d", 1)
	})
	lg("danach")
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 1 || got[0] != "während 1" {
		t.Fatalf("protokolliert: %q", got)
	}
}
