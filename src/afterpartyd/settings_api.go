package main

import (
	"encoding/json"
	"net/http"
	"regexp"
	"time"
)

// PUT /api/settings/<Bereich>: dekodieren, prüfen, speichern. Was ein Bereich erlaubt, prüft sein
// check() neben dem Typ (store.go, viz.go, ...); hier steht nur die Zuordnung.

type sectionFn func(w *webServer, r *http.Request) error

// section baut den Ablauf eines Bereichs. check darf den Wert bereinigen (nil = nichts zu prüfen),
// set übernimmt ihn in die Einstellungen.
func section[T any](check func(*T) error, set func(s *Settings, v T)) sectionFn {
	return func(w *webServer, r *http.Request) error {
		var v T
		if err := decode(r, &v); err != nil {
			return err
		}
		if check != nil {
			if err := check(&v); err != nil {
				return err
			}
		}
		return w.app.st.Update(func(s *Settings) { set(s, v) })
	}
}

var sections = map[string]sectionFn{
	"radio":   section(checkRadio, func(s *Settings, v []Preset) { s.Radio = v }),
	"alarms":  section(checkAlarms, func(s *Settings, v []Alarm) { s.Alarms = v }),
	"buttons": section(checkButtons, func(s *Settings, v map[string]map[string]string) { s.Buttons = v }),
	"mqtt": section((*MQTTSettings).check, func(s *Settings, v MQTTSettings) {
		if v.Pass == "" && sameBroker(v, s.MQTT) { // leer = unverändert, nur bei derselben Verbindung
			v.Pass = s.MQTT.Pass
		}
		s.MQTT = v
	}),
	"wifi":          section((*WifiSettings).check, func(s *Settings, v WifiSettings) { s.Wifi = v }),
	"viz":           section((*VizSettings).check, func(s *Settings, v VizSettings) { s.Viz = v }),
	"sources":       section((*SourceSettings).check, func(s *Settings, v SourceSettings) { s.Sources = v }),
	"eq":            section((*EqSettings).check, func(s *Settings, v EqSettings) { s.Eq = v }),
	"briefing":      putBriefing,
	"homeAssistant": putHA,
	"voice":         putVoice,
	"haLink":        putHALink,
	"holidays":      ignoredSection, // entfernt; eine Version lang angenommen (FORK_NOTES.md, "Regional cleanup")
	"update":        section((*UpdateSettings).check, func(s *Settings, v UpdateSettings) { s.Update = v }),
	"syslog":        section((*SyslogSettings).check, func(s *Settings, v SyslogSettings) { s.Syslog = v }),
	"setup": section(nil, func(s *Settings, v struct {
		Done bool `json:"done"`
	}) {
		s.SetupDone = v.Done
	}),
	"timezone": section((*timezoneReq).check, func(s *Settings, v timezoneReq) { s.Timezone = v.Timezone }),
	"device":   (*webServer).putDevice,
	"https":    (*webServer).putHTTPS,
}

// ignoredSection: ein entfernter Bereich, den Lautsprecher mit einer älteren Version beim Kopieren der Einstellungen
// noch schicken (peers.go). Gültiges JSON wird angenommen und nicht gespeichert, damit das Kopieren nicht abbricht.
func ignoredSection(_ *webServer, r *http.Request) error {
	var v json.RawMessage
	return decode(r, &v)
}

// sameBroker: dieselbe Verbindung (Rechner, Port, Benutzer, TLS, Zertifikatsprüfung). Sonst ginge das gespeicherte
// Passwort an einen anderen Broker, an ein anderes Konto oder ungeschützt (TLS aus, Zertifikat nicht geprüft).
func sameBroker(a, b MQTTSettings) bool {
	return a.Host == b.Host && a.Port == b.Port && a.User == b.User && a.TLS == b.TLS && a.Insecure == b.Insecure
}

func (w *webServer) putSettings(name string, r *http.Request) error {
	put, ok := sections[name]
	if !ok {
		return uiErrorf("unknown section %q", "unbekannter Bereich %q", name)
	}
	return put(w, r)
}

var putHASettings = section((*HASettings).check, func(s *Settings, v HASettings) {
	if v.Token == "" && v.URL == s.HA.URL { // leer = unverändert, nur bei derselben Adresse samt Schema
		v.Token = s.HA.Token
	}
	if v.Link == "" { // nicht geschickt = unverändert
		v.Link = s.HA.Link
	}
	v.TokenSet = false // nur Anzeige (store.Redacted)
	s.HA = v
})

// putHA: Ohne eingetragene Adresse erlaubt der Sprachassistent den Rechner aus der URL (voice_allow.go): neu anwenden.
func putHA(w *webServer, r *http.Request) error {
	if err := putHASettings(w, r); err != nil {
		return err
	}
	if w.app.voice != nil {
		go w.app.voice.Apply()
	}
	return nil
}

// haLinkReq: Anbindung an Home Assistant (legacy: Afterparty-Integration und Wyoming; esphome: ESPHome-API).
type haLinkReq struct {
	Link string `json:"link"`
}

func (v *haLinkReq) check() error {
	if v.Link != "legacy" && v.Link != "esphome" {
		return uiErrorf("connection: legacy or esphome", "Anbindung: legacy oder esphome")
	}
	return nil
}

var putHALinkSettings = section((*haLinkReq).check, func(s *Settings, v haLinkReq) { s.HA.Link = v.Link })

// putHALink: speichern und anwenden (Wyoming und ESPHome-API starten bzw. stoppen).
func putHALink(w *webServer, r *http.Request) error {
	if err := putHALinkSettings(w, r); err != nil {
		return err
	}
	if w.app.voice != nil {
		w.app.voice.Apply()
	}
	return nil
}

var putVoiceSettings = section((*VoiceSettings).check, func(s *Settings, v VoiceSettings) {
	v.HiddenWakeWords = s.Voice.HiddenWakeWords // eigener Weg (PUT /api/voice/wake-words/<name>/hidden)
	s.Voice = v
})

// putVoice speichert und wendet die Einstellung an (Sprachassistent neu starten).
func putVoice(w *webServer, r *http.Request) error {
	if err := putVoiceSettings(w, r); err != nil {
		return err
	}
	if w.app.voice != nil {
		go w.app.voice.Apply()
	}
	return nil
}

// deviceReq: Was eine Seite nicht schickt, bleibt unverändert. Leere Namen gelten als nicht geschickt; die
// Sendspin-Adresse darf leer sein (= automatisch finden), deshalb zählt bei ihr, ob sie überhaupt dabei ist.
type deviceReq struct {
	deviceSettings
	SendspinServer *string `json:"sendspinServer"`
}

func (w *webServer) putDevice(r *http.Request) error {
	a := w.app
	var v deviceReq
	if err := decode(r, &v); err != nil {
		return err
	}
	kv := map[string]string{}
	if v.Name != "" {
		kv["DEVICE_NAME"] = v.Name
	}
	if v.SendspinServer != nil {
		kv["SENDSPIN_SERVER"] = *v.SendspinServer
	}
	if v.DHCPHostname != "" {
		if !validHostname(v.DHCPHostname) {
			return uiErrorf("network name: letters, digits and hyphens only (no spaces), at most 63 characters, not starting or ending with a hyphen, e.g. kitchen-speaker",
				"Name im Netz: nur Buchstaben, Ziffern und Bindestriche (keine Leerzeichen), höchstens 63 Zeichen, nicht mit Bindestrich am Anfang oder Ende, z. B. kueche-lautsprecher")
		}
		kv["DHCP_HOSTNAME"] = v.DHCPHostname
	}
	if v.BluetoothPairing == "button" || v.BluetoothPairing == "always" {
		kv["BLUETOOTH_PAIRING"] = v.BluetoothPairing
	}
	if v.WebPassword != "" {
		if err := checkNewPassword(v.WebPassword); err != nil {
			return err
		}
		h, err := storePassword(a.cfg, v.WebPassword)
		if err != nil {
			return err
		}
		w.login.setHash(h)
	}
	if err := a.cfg.Set(kv); err != nil {
		return err
	}
	if v.StartSound != "" && v.StartSound != a.sounds.StartSound() {
		if err := a.sounds.SetStartSound(v.StartSound); err != nil {
			return err
		}
		a.emit("settings", nil)
	}
	return nil
}

func (w *webServer) putHTTPS(r *http.Request) error {
	a := w.app
	var v httpsSettings
	if err := decode(r, &v); err != nil {
		return err
	}
	kv, err := httpsConfig(v, readHTTPSSettings(a.cfg))
	if err != nil {
		return err
	}
	if err := sealConfigSecrets(dataDir, kv); err != nil {
		return err
	}
	if err := a.cfg.Set(kv); err != nil {
		return err
	}
	// die Weboberfläche startet mit der neuen Art neu (der Hook startet afterpartyd binnen 30 s wieder)
	if !demoMode {
		logf("HTTPS: setting changed (%q), web interface restarting", kv["WEB_TLS"])
		go func() { time.Sleep(time.Second); restartService("afterpartyd") }()
	}
	return nil
}

// hostLabel: ein Rechnername nach RFC 1123 (ein Teil, ohne Punkte).
var hostLabel = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)

// validHostname: als Name im Netz (DHCP, mDNS, Zertifikat) brauchbar.
func validHostname(s string) bool { return hostLabel.MatchString(s) }

var putBriefingSettings = section((*BriefingSettings).check, func(s *Settings, v BriefingSettings) { s.Briefing = v })

// putBriefing: Vorlagen für Home Assistant laufen mit dessen Administrator-Token, die TTS-Adresse bekommt jeden Text.
// Beides ändert nur eine angemeldete Sitzung; ein API-Schlüssel (auch die Kopie an andere Afterparty) ändert den Rest.
func putBriefing(w *webServer, r *http.Request) error {
	if keyScope(r) == "" {
		return putBriefingSettings(w, r)
	}
	var v BriefingSettings
	if err := decode(r, &v); err != nil {
		return err
	}
	if err := v.check(); err != nil {
		return err
	}
	var err error
	uerr := w.app.st.Update(func(s *Settings) {
		if !sameHAItems(s.Briefing, v) {
			err = errKeyBriefing
			return
		}
		s.Briefing = v
	})
	if err != nil {
		return err
	}
	return uerr
}

var errKeyBriefing = uiErrorf("Home Assistant templates and the TTS address can only be changed when signed in",
	"Vorlagen für Home Assistant und die TTS-Adresse ändert nur eine angemeldete Sitzung")

// sameHAItems: gleiche Vorlagen (Reihenfolge egal, an/aus egal) und gleiche Sprachausgabe
func sameHAItems(a, b BriefingSettings) bool {
	if a.TTS != b.TTS || a.TTSURL != b.TTSURL {
		return false
	}
	n := map[string]int{}
	for _, it := range a.Items {
		if it.Type == "ha" {
			n[it.Text]++
		}
	}
	for _, it := range b.Items {
		if it.Type == "ha" {
			n[it.Text]--
		}
	}
	for _, c := range n {
		if c != 0 {
			return false
		}
	}
	return true
}
