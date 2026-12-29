package esphomeapi

// Server der ESPHome-API (Gerät). Er beantwortet selbst, was jedes ESPHome-Gerät gleich beantwortet (Gruß, Ping,
// Abmelden, Geräteinfo, Liste der Entitäten, Zustände, Uhrzeit) und reicht alles andere an den Handler weiter.
// Mit Schlüssel nur verschlüsselt (Noise); ohne Schlüssel lässt sich das Gerät nur koppeln (pairing.go).

import (
	"errors"
	"log"
	"net"
	"sync"
	"time"
)

// API-Version, die das Gerät meldet (Medienspieler mit feature_flags ab 1.11, Sprachassistent mit Flags ab 1.10,
// Fähigkeiten und Sendspin-Pairing-Token ab 1.15)
const (
	APIVersionMajor = 1
	APIVersionMinor = 15
)

// Handler: was das Gerät ausmacht.
type Handler interface {
	DeviceInfo() DeviceInfoResponse
	Entities() []Message // ListEntities…Response, ohne Done
	States() []Message   // aktuelle Zustände aller Entitäten
	Handle(c *Conn, m Message)
	Closed(c *Conn)
}

// CapabilitiesHandler: wahlweise am Handler; sonst meldet der Server nur die Sprachfunktionen aus der Geräteinfo.
type CapabilitiesHandler interface {
	Capabilities() DeviceCapabilitiesResponse
}

// SendspinHandler: wahlweise am Handler, wenn das Gerät einen Sendspin-Client hat, der mit Token koppelt; sonst
// lautet die Antwort "abgeschaltet". Der Token geht nur über eine Verbindung mit dem Schlüssel hinaus (pairingMessage).
type SendspinHandler interface {
	SendspinPairingToken() SendspinPairingTokenResponse
}

// Server: Name und MAC (12 Hexziffern, klein) erscheinen im Gruß vor dem Handschlag.
type Server struct {
	Name    string
	MAC     string
	Handler Handler
	SaveKey func(key []byte) error // speichert den Schlüssel von Home Assistant (nil: vergessen); nil: nicht änderbar
	Logf    func(format string, args ...any)

	mu        sync.Mutex
	psk       *noiseResponder // nil: noch kein Schlüssel, koppelbar (pairing.go)
	gen       int             // zählt die Schlüsselwechsel
	conns     map[*Conn]bool
	unproven  map[*Conn]bool // without the key so far (limits.go)
	refusedAt time.Time      // last log line about refused connections
	pingAfter time.Duration  // so lange ohne Nachricht von Home Assistant: selbst einen Ping schicken
	idle      time.Duration  // so lange ohne Nachricht: Verbindung tot, trennen
}

// NewServer: psk ist der gemeinsame Schlüssel (32 Byte); nil: noch keiner, das Gerät ist koppelbar.
func NewServer(name, mac string, psk []byte, h Handler) (*Server, error) {
	r, err := newKey(psk)
	if err != nil {
		return nil, err
	}
	return &Server{Name: name, MAC: mac, Handler: h, psk: r, conns: map[*Conn]bool{}, unproven: map[*Conn]bool{}, pingAfter: pingAfter, idle: idleTimeout}, nil
}

func (s *Server) logf(format string, args ...any) {
	if s.Logf != nil {
		s.Logf(format, args...)
	} else {
		log.Printf(format, args...)
	}
}

// Serve nimmt Verbindungen an, bis der Listener schließt.
func (s *Server) Serve(ln net.Listener) error {
	for {
		nc, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			time.Sleep(100 * time.Millisecond)
			continue
		}
		if c := s.admit(nc); c != nil {
			go s.serveConn(c)
		}
	}
}

func (s *Server) serveConn(c *Conn) {
	nc := c.nc
	defer s.proven(c)
	s.mu.Lock()
	psk := s.psk
	c.paired, c.gen = psk != nil, s.gen
	s.mu.Unlock()
	if err := c.handshake(psk, s.Name, s.MAC); err != nil {
		s.logf("ESPHome API: handshake with %s failed (%v)", nc.RemoteAddr(), err)
		c.Close()
		return
	}
	s.mu.Lock()
	if c.gen != s.gen { // Schlüssel während des Handschlags gewechselt
		s.mu.Unlock()
		c.Close()
		return
	}
	s.conns[c] = true
	pingAfter, idle := s.pingAfter, s.idle
	s.mu.Unlock()
	// Home Assistant pingt nur, solange vom Gerät nichts kommt; schickt das Gerät laufend Zustände, schweigt es. Wie
	// ESPHome fragt das Gerät darum nach pingAfter ohne Nachricht selbst nach; die Antwort hält die Verbindung offen.
	ping := time.AfterFunc(pingAfter, func() { c.Send(&PingRequest{}) })
	defer ping.Stop()
	defer func() {
		if r := recover(); r != nil { // ein Fehler im Gerät trennt nur diese Verbindung
			s.logf("ESPHome API: error with %s: %v", nc.RemoteAddr(), r)
		}
		s.mu.Lock()
		delete(s.conns, c)
		s.mu.Unlock()
		c.Close()
		s.Handler.Closed(c)
	}()
	// The first handshake message can be recorded and sent again without the key; only a message encrypted for this very
	// connection proves it. Clients send one at once (HelloRequest).
	first, wait := true, min(idle, handshakeTimeout)
	for {
		typ, data, err := c.readMessage(wait)
		if err != nil {
			// Grund festhalten: Gegenseite zu (EOF), Netz weg (Zeitüberschreitung, Reset) oder kaputter Rahmen
			s.logf("ESPHome API: connection from %s ended (%v)", nc.RemoteAddr(), err)
			return
		}
		if first {
			first, wait = false, idle
			if c.paired && !c.plain {
				s.proven(c)
			}
		}
		ping.Reset(pingAfter)
		mk, ok := incoming[typ]
		if !ok {
			continue
		}
		m := mk()
		if Unmarshal(data, m) != nil {
			s.logf("ESPHome API: invalid message %d from %s", typ, nc.RemoteAddr())
			return
		}
		if !c.paired && !pairingMessage(m) {
			continue
		}
		if !s.builtin(c, m) {
			return
		}
	}
}

// builtin beantwortet die allgemeinen Nachrichten; false: Verbindung beenden.
func (s *Server) builtin(c *Conn, m Message) bool {
	switch m := m.(type) {
	case *HelloRequest:
		c.Send(&HelloResponse{APIVersionMajor: APIVersionMajor, APIVersionMinor: APIVersionMinor,
			ServerInfo: "afterparty", Name: s.Name})
	case *AuthenticationRequest:
		c.Send(&AuthenticationResponse{}) // kein Passwort: geschützt durch die Verschlüsselung
	case *DisconnectRequest:
		s.logf("ESPHome API: %s asked to disconnect", c.Remote)
		c.Send(&DisconnectResponse{})
		return false
	case *DisconnectResponse:
		return false
	case *PingRequest:
		c.Send(&PingResponse{})
	case *PingResponse:
	case *DeviceInfoRequest:
		di := s.Handler.DeviceInfo()
		di.APIEncryptionSupported, di.APIEncryptionProvisionable = true, !c.paired
		c.Send(&di)
	case *NoiseEncryptionSetKeyRequest:
		s.answerSetKey(c, m.Key)
	case *DeviceCapabilitiesRequest:
		c.Send(s.capabilities())
	case *SendspinPairingTokenRequest:
		c.Send(s.sendspinToken())
	case *ListEntitiesRequest:
		c.Send(append(s.Handler.Entities(), &ListEntitiesDoneResponse{})...)
	case *SubscribeStatesRequest:
		c.Subscribe("states", true)
		c.Send(s.Handler.States()...)
	case *SubscribeHomeassistantServicesRequest:
		c.Send(&GetTimeRequest{})
	default:
		s.Handler.Handle(c, m)
	}
	return true
}

// answerSetKey: erst antworten, dann Verbindungen mit dem alten Schlüssel trennen.
func (s *Server) answerSetKey(c *Conn, key []byte) {
	ok := s.setKey(c, key)
	c.Send(&NoiseEncryptionSetKeyResponse{Success: ok})
	if ok {
		s.dropOld()
	}
}

func (s *Server) sendspinToken() *SendspinPairingTokenResponse {
	if h, ok := s.Handler.(SendspinHandler); ok {
		r := h.SendspinPairingToken()
		return &r
	}
	return &SendspinPairingTokenResponse{Status: SendspinTokenDisabled}
}

func (s *Server) capabilities() *DeviceCapabilitiesResponse {
	if h, ok := s.Handler.(CapabilitiesHandler); ok {
		r := h.Capabilities()
		return &r
	}
	return &DeviceCapabilitiesResponse{VoiceAssistant: VoiceAssistantCapabilities{
		FeatureFlags: s.Handler.DeviceInfo().VoiceAssistantFeatureFlags}}
}

// Broadcast schickt Nachrichten an alle Clients mit dem Abo topic.
func (s *Server) Broadcast(topic string, msgs ...Message) {
	for _, c := range s.Conns() {
		if c.Subscribed(topic) {
			c.Send(msgs...)
		}
	}
}

// Conns: alle verbundenen Clients.
func (s *Server) Conns() []*Conn {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*Conn, 0, len(s.conns))
	for c := range s.conns {
		out = append(out, c)
	}
	return out
}

// CloseAll trennt alle Clients (etwa nach einem neuen Schlüssel).
func (s *Server) CloseAll() {
	for _, c := range s.Conns() {
		c.Close()
	}
}
