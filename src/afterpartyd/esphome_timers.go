package main

import (
	"strconv"
	"strings"
	"sync"
	"time"

	"afterparty/esphomeapi"
)

// Timer von Home Assistant nach einer Trennung. Die ESPHome-API meldet Timer nur als Änderungen (gestartet, geändert,
// abgebrochen, fertig); was Home Assistant ändert, während der Lautsprecher getrennt ist, erfährt er nie, und beim
// Verbinden schickt Home Assistant keine Liste. Es lässt aber Geräte Zustände seiner Entitäten abonnieren: der
// Lautsprecher abonniert seine Timer-Liste (timer_list.<gerät>_timers, Zustand = Anzahl laufender Timer). Der erste
// Zustand nach dem Verbinden gleicht ab (voiceSat.reconcileTimers). Mehr als die Anzahl verrät Home Assistant so
// nicht: keine Kennungen, keine Restzeiten.

type timerSync struct {
	mu    sync.Mutex
	since map[*esphomeapi.Conn]time.Time // Verbindungen, deren erster Zustand der Liste aussteht, seit wann
}

// timerListEntity: Kennung, unter der Home Assistant die Timer-Liste anlegt (Gerätename + "Timers", englisch;
// umbenannt oder in einer anderen Sprache angelegt findet der Lautsprecher sie nicht und gleicht nicht ab).
func (s *esphomeSvc) timerListEntity() string {
	return "timer_list." + haSlug(s.a.cfg.Get("DEVICE_NAME", hw.DefaultName)) + "_timers"
}

// haSlug wie slugify von Home Assistant für übliche Namen: klein, Umlaute umschrieben, sonst "_".
func haSlug(name string) string {
	r := strings.NewReplacer("ä", "a", "ö", "o", "ü", "u", "Ä", "a", "Ö", "o", "Ü", "u", "ß", "ss")
	var b strings.Builder
	under := false
	for _, c := range strings.ToLower(r.Replace(name)) {
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' {
			b.WriteRune(c)
			under = false
		} else if !under && b.Len() > 0 {
			b.WriteByte('_')
			under = true
		}
	}
	return strings.TrimSuffix(b.String(), "_")
}

// subscribeHAStates: Home Assistant fragt nach den Zuständen, die das Gerät abonniert (bei jedem Verbinden).
func (s *esphomeSvc) subscribeHAStates(c *esphomeapi.Conn) {
	s.tsync.mu.Lock()
	if s.tsync.since == nil {
		s.tsync.since = map[*esphomeapi.Conn]time.Time{}
	}
	s.tsync.since[c] = s.a.clock()
	s.tsync.mu.Unlock()
	c.Send(&esphomeapi.SubscribeHomeAssistantStateResponse{EntityID: s.timerListEntity()})
}

// haState: Zustand einer abonnierten Entität; nur der erste der Timer-Liste je Verbindung gleicht ab, spätere
// Änderungen kommen ohnehin als Timer-Ereignisse.
func (s *esphomeSvc) haState(c *esphomeapi.Conn, m *esphomeapi.HomeAssistantStateResponse) {
	if m.EntityID != s.timerListEntity() || m.Attribute != "" {
		return
	}
	s.tsync.mu.Lock()
	since, first := s.tsync.since[c]
	delete(s.tsync.since, c)
	s.tsync.mu.Unlock()
	n, err := strconv.Atoi(m.State)
	if first && err == nil && n >= 0 && s.a.voice != nil {
		s.a.voice.reconcileTimers(n, since)
	}
}

func (s *esphomeSvc) timerSyncClosed(c *esphomeapi.Conn) {
	s.tsync.mu.Lock()
	delete(s.tsync.since, c)
	s.tsync.mu.Unlock()
}
