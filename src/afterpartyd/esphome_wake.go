package main

import (
	"context"
	"encoding/json"
	"net/url"
	"path"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"afterparty/esphomeapi"
	"afterparty/mediaurl"
)

// Aktivierungswörter aus Home Assistant (config/custom_wake_words), wie linux-voice-assistant: Home Assistant schickt
// sie mit jeder Konfigurationsanfrage. Brauchbare (microWakeWord, Größe, SHA-256, http(s)) stehen in der Auswahl als
// "Download from HA - <Wortform>" (Kennung ha_<id>); gewählt wird das Modell geladen (Beschreibung, daneben
// <id>.tflite), Größe und SHA-256 verglichen, geprüft (wake_check.go) und installiert (wake-custom/ha). Ändern sich
// die Namen (Laden, Hochladen, Löschen, Ausblenden), verbindet Home Assistant neu, um die Liste zu lesen, und danach
// noch einmal: ist dann nur ein Wort aktiv, stellt Home Assistant damit seine erste Auswahl wieder her, falls deren Name
// wegfiel. Gemeldet werden immer alle aktiven Wörter; fehlt eines, fällt seine Auswahl auf "No wake word", und die
// zweite stellt Home Assistant nie selbst wieder her.

const (
	haDownloadPrefix = "Download from HA - "
	haMaxOffers      = 32
	haURLMax         = 4096
	haReconnectDelay = time.Second
	haDownloadTime   = 30 * time.Second
	haCheckWait      = 4 * time.Second // Home Assistant wartet 5 s auf die Konfiguration
)

// Schritte des Neulesens der Liste (reload.py in linux-voice-assistant).
const (
	reloadNone = iota
	reloadNamesChanged
	reloadRestore
)

type wakeExt struct {
	mu     sync.Mutex
	offers map[string]esphomeapi.VoiceAssistantExternalWakeWord // nach Kennung ha_<id>
	cancel context.CancelFunc                                   // laufendes Laden
	gen    int                                                  // Stand der Auswahl
	reload int
	sent   string // zuletzt an Home Assistant gemeldete Liste (wakeListSig), leer: noch keine
}

// wakeListSig: was Home Assistant von den Aktivierungswörtern sieht (angebotene mit Kennung und Wortform, aktive).
func wakeListSig(r *esphomeapi.VoiceAssistantConfigurationResponse) string {
	var b strings.Builder
	for _, w := range r.AvailableWakeWords {
		b.WriteString(w.ID + "=" + w.WakeWord + ";")
	}
	return b.String() + "|" + strings.Join(r.ActiveWakeWords, ";")
}

// usableOffer: Angebot, das der Lautsprecher laden kann (alles andere wird nicht angeboten).
func usableOffer(e esphomeapi.VoiceAssistantExternalWakeWord) bool {
	return e.ModelType == "micro" && e.ModelSize > 0 && e.ModelSize <= wakeMaxModel && sha256Hex.MatchString(e.ModelHash) &&
		len(e.URL) <= haURLMax && mediaurl.Check(e.URL) == nil && wakePhraseOK(e.WakeWord) && e.ID != ""
}

// setOffers: Angebote einer Konfigurationsanfrage (ersetzen die vorigen).
func (s *esphomeSvc) setOffers(list []esphomeapi.VoiceAssistantExternalWakeWord) {
	offers := map[string]esphomeapi.VoiceAssistantExternalWakeWord{}
	for _, e := range list[:min(len(list), haMaxOffers)] {
		id := "ha_" + wakeID(e.ID)
		if _, dup := offers[id]; !dup && usableOffer(e) {
			offers[id] = e
		}
	}
	if len(list) > 0 {
		logf("ESPHome API: Home Assistant offers %d wake words, %d usable", len(list), len(offers))
	}
	s.ext.mu.Lock()
	s.ext.offers = offers
	s.ext.mu.Unlock()
}

func (s *esphomeSvc) offer(id string) (esphomeapi.VoiceAssistantExternalWakeWord, bool) {
	s.ext.mu.Lock()
	defer s.ext.mu.Unlock()
	e, ok := s.ext.offers[id]
	return e, ok
}

// offeredDownloads: Angebote, die noch nicht installiert sind, mit eindeutigem Namen.
func (s *esphomeSvc) offeredDownloads(taken map[string]bool) []esphomeapi.VoiceAssistantWakeWord {
	s.ext.mu.Lock()
	ids := make([]string, 0, len(s.ext.offers))
	for id := range s.ext.offers {
		ids = append(ids, id)
	}
	offers := s.ext.offers
	s.ext.mu.Unlock()
	sort.Strings(ids)
	var out []esphomeapi.VoiceAssistantWakeWord
	for _, id := range ids {
		e := offers[id]
		name := haDownloadPrefix + e.WakeWord
		if _, installed := ownerModel(id); installed || taken[strings.ToLower(name)] {
			continue
		}
		taken[strings.ToLower(name)] = true
		langs := e.TrainedLanguages
		if len(langs) == 0 {
			langs = []string{"en"}
		}
		out = append(out, esphomeapi.VoiceAssistantWakeWord{ID: id, WakeWord: name, TrainedLanguages: langs})
	}
	return out
}

// configHandshake: Antwort auf eine Konfigurationsanfrage, mit dem Schritt des Neulesens.
func (s *esphomeSvc) configHandshake(m *esphomeapi.VoiceAssistantConfigurationRequest) *esphomeapi.VoiceAssistantConfigurationResponse {
	s.setOffers(m.ExternalWakeWords)
	if !s.a.wakeChecked.wait(haCheckWait) {
		logf("ESPHome API: wake word check after the start still running; Home Assistant may show \"No wake word\" for it")
	}
	r := s.voiceConfig()
	s.ext.mu.Lock()
	s.ext.sent = wakeListSig(r)
	step := s.ext.reload
	switch step {
	case reloadNamesChanged:
		s.ext.reload = reloadRestore
	case reloadRestore:
		s.ext.reload = reloadNone
	}
	s.ext.mu.Unlock()
	if step == reloadNamesChanged {
		logf("ESPHome API: Home Assistant read the wake word list, reconnecting once more to restore its selection")
		s.reconnectSoon()
	}
	return r
}

// wakeNamesChanged: Namen der Aktivierungswörter vielleicht geändert; Home Assistant liest die Liste neu, wenn sie
// anders ist als die zuletzt gemeldete. Gleich (Neuprüfung nach einem Update bestanden) oder noch keine gemeldet
// (Home Assistant liest sie beim Verbinden): kein Neuverbinden.
func (s *esphomeSvc) wakeNamesChanged() {
	cur := wakeListSig(s.voiceConfig())
	s.ext.mu.Lock()
	same := s.ext.sent == "" || s.ext.sent == cur
	if !same {
		s.ext.reload = reloadNamesChanged
	}
	s.ext.mu.Unlock()
	if !same {
		s.reconnectSoon()
	}
}

// reconnectSoon: nach einer Sekunde alle Verbindungen schließen (Home Assistant verbindet sofort neu); nicht während
// einer Anfrage an den Sprachassistenten (höchstens eine Minute warten).
func (s *esphomeSvc) reconnectSoon() {
	go func() {
		time.Sleep(haReconnectDelay)
		for i := 0; i < 60 && s.voiceBusy(); i++ {
			time.Sleep(time.Second)
		}
		s.mu.Lock()
		srv := s.srv
		s.mu.Unlock()
		if srv != nil {
			logf("ESPHome API: wake word names changed, Home Assistant reconnects")
			srv.CloseAll()
		}
	}()
}

func (s *esphomeSvc) voiceBusy() bool {
	s.voice.mu.Lock()
	defer s.voice.mu.Unlock()
	return s.voice.run
}

// needsDownload: gewählte Angebote, die fehlen oder anders sind als installiert (Prüfsumme).
func (s *esphomeSvc) needsDownload(ids []string) []esphomeapi.VoiceAssistantExternalWakeWord {
	var out []esphomeapi.VoiceAssistantExternalWakeWord
	cat := wakeCatalog(nil, s.a.version)
	for _, id := range ids {
		e, ok := s.offer(id)
		if !ok {
			continue
		}
		if i := slices.IndexFunc(cat, byName(id)); i >= 0 && cat[i].SHA256 == e.ModelHash && cat[i].Error == "" {
			continue
		}
		out = append(out, e)
	}
	return out
}

// startDownloads: Angebote laden und danach die Auswahl übernehmen; eine neuere Auswahl bricht ab (gen).
func (s *esphomeSvc) startDownloads(ids []string, list []esphomeapi.VoiceAssistantExternalWakeWord) {
	ctx, cancel := context.WithTimeout(context.Background(), haDownloadTime*time.Duration(len(list)))
	s.ext.mu.Lock()
	s.ext.cancel = cancel
	gen := s.ext.gen
	s.ext.mu.Unlock()
	go func() {
		defer cancel()
		for _, e := range list {
			if _, err := s.a.downloadHAWake(ctx, e); err != nil {
				logf("ESPHome API: wake word %s from Home Assistant not installed: %v", e.ID, err)
			}
		}
		s.ext.mu.Lock()
		current := s.ext.gen == gen
		s.ext.mu.Unlock()
		if current {
			s.applyWakeWords(ids)
		}
	}()
}

// newSelection: neue Auswahl aus Home Assistant; bricht ein laufendes Laden ab.
func (s *esphomeSvc) newSelection() {
	s.ext.mu.Lock()
	s.ext.gen++
	if s.ext.cancel != nil {
		s.ext.cancel()
		s.ext.cancel = nil
	}
	s.ext.mu.Unlock()
}

// downloadHAWake: Beschreibung und Modell eines Angebots laden, Größe und SHA-256 vergleichen, Wortform aus dem
// Angebot übernehmen (so heißt es in Home Assistant), prüfen und installieren.
func (a *app) downloadHAWake(ctx context.Context, e esphomeapi.VoiceAssistantExternalWakeWord) (wakeModel, error) {
	manifest, err := fetchWakeFile(ctx, e.URL, wakeJSONMax)
	if err != nil {
		return wakeModel{}, err
	}
	u, err := url.Parse(e.URL)
	if err != nil {
		return wakeModel{}, err
	}
	u.Path = path.Join(path.Dir(u.Path), e.ID+".tflite")
	u.RawPath, u.RawQuery = "", ""
	model, err := fetchWakeFile(ctx, u.String(), wakeMaxModel)
	if err != nil {
		return wakeModel{}, err
	}
	if len(model) != int(e.ModelSize) || sha256Of(model) != e.ModelHash {
		return wakeModel{}, uiErrorf("size or SHA-256 of the model differs from the offer", "Größe oder SHA-256 des Modells weicht vom Angebot ab")
	}
	var j map[string]any
	if err := json.Unmarshal(manifest, &j); err != nil {
		return wakeModel{}, uiErrorf("description is not valid JSON", "Beschreibung ist kein gültiges JSON")
	}
	j["wake_word"] = e.WakeWord
	if len(e.TrainedLanguages) > 0 {
		j["trained_languages"] = e.TrainedLanguages
	}
	manifest, _ = json.Marshal(j)
	if ctx.Err() != nil {
		return wakeModel{}, ctx.Err()
	}
	return a.installWake("ha", wakeID(e.ID), manifest, model)
}
