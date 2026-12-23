package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// Prüfungen von putSettings je Bereich: Meldungen wörtlich, Grenzen, Reihenfolge bei mehreren Fehlern.

type putCase struct {
	name, section, body string
	err                 string // wörtliche Fehlermeldung, leer = gültig
	check               func(t *testing.T, s Settings)
}

func runPutCases(t *testing.T, cases []putCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ta := newTestApp(t, "2026-01-05 08:00:00")
			w := &webServer{app: ta.app}
			r := httptest.NewRequest(http.MethodPut, "/api/settings/"+c.section, strings.NewReader(c.body))
			err := w.putSettings(c.section, r)
			if c.err != "" {
				if err == nil || err.Error() != c.err {
					t.Fatalf("Fehler %v, erwartet %q", err, c.err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unerwarteter Fehler: %v", err)
			}
			if c.check != nil {
				c.check(t, ta.st.S)
			}
		})
	}
}

func TestPutRadioAlarmsButtons(t *testing.T) {
	runPutCases(t, []putCase{
		{name: "radio ok", section: "radio", body: `[{"name":" A ","url":" https://x.de/s "}]`, check: func(t *testing.T, s Settings) {
			if len(s.Radio) != 1 || s.Radio[0].Name != "A" || s.Radio[0].URL != "https://x.de/s" {
				t.Fatalf("%+v", s.Radio)
			}
		}},
		{name: "radio http", section: "radio", body: `[{"name":"A","url":"http://x"}]`},
		{name: "radio ohne Name", section: "radio", body: `[{"name":"","url":"http://x"}]`, err: "Sender 1: Name und http(s)-Adresse nötig"},
		{name: "radio ftp", section: "radio", body: `[{"name":"A","url":"http://x"},{"name":"B","url":"ftp://x"}]`, err: "Sender 2: Name und http(s)-Adresse nötig"},
		{name: "radio kaputt", section: "radio", body: `[`, err: "unexpected EOF"},
		{name: "radio Tab in Adresse", section: "radio", body: `[{"name":"A","url":"http://x/a\t!\tfakesink"}]`, err: "Sender 1: Name und http(s)-Adresse nötig"},
		{name: "radio Anführungszeichen", section: "radio", body: `[{"name":"A","url":"http://x/a\"b"}]`, err: "Sender 1: Name und http(s)-Adresse nötig"},
		{name: "alarm Adresse mit Tab", section: "alarms", body: `[{"time":"07:30","source":"url:http://x/a\tb"}]`, err: "Wecker 1: Adresse enthält Leerraum, Anführungszeichen, Backslash oder Steuerzeichen"},

		{name: "alarm Grenzen", section: "alarms", body: `[{"time":"07:30","volume":500,"rampSecs":-1,"snoozeMin":99,"maxMins":999,"sunriseMin":61,"fadeOutSecs":121,"skipDate":"quatsch"}]`,
			check: func(t *testing.T, s Settings) {
				a := s.Alarms[0]
				if a.ID == "" || a.Volume != 100 || a.RampSecs != 0 || a.Snooze != 60 || a.MaxMins != 240 || a.Sunrise != 60 || a.FadeOut != 120 || a.SkipDate != "" {
					t.Fatalf("%+v", a)
				}
			}},
		{name: "alarm Obergrenzen", section: "alarms", body: `[{"id":"x","time":"07:30","rampSecs":5000,"skipDate":"2026-02-03"}]`,
			check: func(t *testing.T, s Settings) {
				if a := s.Alarms[0]; a.ID != "x" || a.RampSecs != 1800 || a.SkipDate != "2026-02-03" {
					t.Fatalf("%+v", a)
				}
			}},
		{name: "alarm Zeit", section: "alarms", body: `[{"time":"07:30"},{"time":"7.30"}]`, err: "Wecker 2: Uhrzeit HH:MM nötig"},
		{name: "alarm Zeit vor Adresse", section: "alarms", body: `[{"time":"x","source":"url:ftp://a"}]`, err: "Wecker 1: Uhrzeit HH:MM nötig"},
		{name: "alarm Adresse", section: "alarms", body: `[{"time":"07:30","source":"url:ftp://a"}]`, err: "Wecker 1: Adresse muss mit http:// oder https:// beginnen"},
		{name: "alarm Adresse ok", section: "alarms", body: `[{"time":"07:30","source":"url:http://a"},{"time":"07:30","source":"radio:1"}]`},

		{name: "tasten ok", section: "buttons", body: `{"mic":{"short":"mute_toggle"}}`},
		{name: "tasten unbekannt", section: "buttons", body: `{"mic":{"short":"gibtsnicht"}}`, err: `Taste mic/short: unbekannte Aktion "gibtsnicht"`},
	})
}

func TestPutMQTTWifiViz(t *testing.T) {
	runPutCases(t, []putCase{
		{name: "mqtt Standard", section: "mqtt", body: `{"host":"h"}`, check: func(t *testing.T, s Settings) {
			if s.MQTT.Port != 1883 || s.MQTT.Discovery != "homeassistant" {
				t.Fatalf("%+v", s.MQTT)
			}
		}},
		{name: "mqtt TLS", section: "mqtt", body: `{"tls":true}`, check: func(t *testing.T, s Settings) {
			if s.MQTT.Port != 8883 {
				t.Fatalf("%+v", s.MQTT)
			}
		}},
		{name: "mqtt TLS eigener Port", section: "mqtt", body: `{"tls":true,"port":9999,"discovery":"x"}`, check: func(t *testing.T, s Settings) {
			if s.MQTT.Port != 9999 || s.MQTT.Discovery != "x" {
				t.Fatalf("%+v", s.MQTT)
			}
		}},
		{name: "wifi unten", section: "wifi", body: `{"intervalSec":1,"lossPct":0,"rttMs":1,"penaltyMins":0}`, check: func(t *testing.T, s Settings) {
			if w := s.Wifi; w.IntervalSec != 10 || w.LossPct != 1 || w.RttMs != 20 || w.PenaltyMins != 1 {
				t.Fatalf("%+v", w)
			}
		}},
		{name: "wifi oben", section: "wifi", body: `{"intervalSec":9999,"lossPct":101,"rttMs":99999,"penaltyMins":9999}`, check: func(t *testing.T, s Settings) {
			if w := s.Wifi; w.IntervalSec != 600 || w.LossPct != 100 || w.RttMs != 5000 || w.PenaltyMins != 1440 {
				t.Fatalf("%+v", w)
			}
		}},
		{name: "viz Grenzen", section: "viz", body: `{"mode":"pulse","color":"custom","rgb":[-5,300,7],"brightness":1,"rotate":99}`, check: func(t *testing.T, s Settings) {
			if v := s.Viz; v.Brightness != 5 || v.Rotate != 11 || v.RGB != [3]int{0, 255, 7} {
				t.Fatalf("%+v", v)
			}
		}},
		{name: "viz hell", section: "viz", body: `{"mode":"off","color":"rainbow","brightness":500,"rotate":-3}`, check: func(t *testing.T, s Settings) {
			if v := s.Viz; v.Brightness != 100 || v.Rotate != 0 {
				t.Fatalf("%+v", v)
			}
		}},
		{name: "viz Anzeige", section: "viz", body: `{"mode":"x","color":"y"}`, err: `unbekannte Anzeige "x"`},
		{name: "viz Farbe", section: "viz", body: `{"mode":"off","color":"y"}`, err: `unbekannte Farbe "y"`},
	})
}

func TestPutSourcesEqBriefing(t *testing.T) {
	runPutCases(t, []putCase{
		{name: "quellen Regel", section: "sources", body: `{"policy":"x"}`, err: "Quellen-Regel last oder mix"},
		{name: "quellen Grenzen", section: "sources", body: `{"policy":"mix","max":500,"duckDB":99,"limits":{"a":{"max":200,"start":-1,"trimDB":50},"b":{"max":0,"start":0,"trimDB":0}}}`,
			check: func(t *testing.T, s Settings) {
				v := s.Sources
				if v.Max != 100 || v.DuckDB != 40 || len(v.Limits) != 1 || v.Limits["a"] != (SourceLimit{Max: 100, Start: 0, TrimDB: 20}) {
					t.Fatalf("%+v", v)
				}
			}},
		{name: "eq Grenzen", section: "eq", body: `{"version":7,"bass":50,"treble":-50,"room":[{"hz":5,"db":9,"q":0}]}`, check: func(t *testing.T, s Settings) {
			v := s.Eq
			if v.Version != 1 || v.Bass != 12 || v.Treble != -12 || len(v.Room) != 1 || v.Room[0] != (PEQBand{Hz: 20, DB: 6, Q: 0.3}) {
				t.Fatalf("%+v", v)
			}
		}},

		{name: "briefing Sprache", section: "briefing", body: `{"lang":"fr"}`, check: func(t *testing.T, s Settings) {
			if s.Briefing.Lang != "en" { // unbekannt: Englisch
				t.Fatalf("%+v", s.Briefing)
			}
		}},
		{name: "briefing en", section: "briefing", body: `{"lang":"en"}`, check: func(t *testing.T, s Settings) {
			if s.Briefing.Lang != "en" {
				t.Fatalf("%+v", s.Briefing)
			}
		}},
		{name: "briefing Ort", section: "briefing", body: `{"lat":91}`, err: "Ort: Koordinaten ungültig"},
		{name: "briefing Ort Lon", section: "briefing", body: `{"lon":-181}`, err: "Ort: Koordinaten ungültig"},
		{name: "briefing Ort vor Bausteinen", section: "briefing", body: `{"lat":91,"items":[{"type":"x"}]}`, err: "Ort: Koordinaten ungültig"},
		{name: "briefing zu viele", section: "briefing", body: `{"items":[` + strings.Repeat(`{"type":"text"},`, 20) + `{"type":"text"}]}`, err: "höchstens 20 Bausteine"},
		{name: "briefing 20", section: "briefing", body: `{"items":[` + strings.Repeat(`{"type":"text"},`, 19) + `{"type":"text"}]}`},
		{name: "briefing Art", section: "briefing", body: `{"items":[{"type":"text"},{"type":"x"}]}`, err: `Baustein 2: unbekannte Art "x"`},
		{name: "briefing Kalender ohne Adresse", section: "briefing", body: `{"items":[{"type":"calendar","on":true,"name":"K","url":"ftp://x"}]}`, err: "Baustein 1 (K): Adresse nötig"},
		{name: "briefing Podcast ohne Adresse", section: "briefing", body: `{"items":[{"type":"podcast","on":true,"name":"P"}]}`, err: "Baustein 1 (P): Adresse nötig"},
		{name: "briefing Kalender aus", section: "briefing", body: `{"items":[{"type":"calendar","on":false,"url":"ftp://x"}]}`},
		{name: "briefing webcal", section: "briefing", body: `{"items":[{"type":"calendar","on":true,"url":"webcal://x"},{"type":"podcast","on":true,"url":"http://x"},{"type":"calendar","on":true,"url":"https://x","days":9}]}`,
			check: func(t *testing.T, s Settings) {
				if s.Briefing.Items[2].Days != 7 {
					t.Fatalf("%+v", s.Briefing.Items)
				}
			}},
		{name: "briefing Baustein 1 vor Art 2", section: "briefing", body: `{"items":[{"type":"calendar","on":true,"url":""},{"type":"x"}]}`, err: "Baustein 1 (): Adresse nötig"},
		{name: "briefing Sprachausgabe", section: "briefing", body: `{"tts":"x"}`, err: "Sprachausgabe: ha, url oder leer"},
		{name: "briefing Sprachausgabe Adresse", section: "briefing", body: `{"tts":"url","ttsUrl":"http://x"}`, err: "Sprachausgabe: Adresse braucht {text}"},
		{name: "briefing Sprachausgabe ok", section: "briefing", body: `{"tts":"url","ttsUrl":"http://x?t={text}","then":"radio:1"}`},
		{name: "briefing danach", section: "briefing", body: `{"then":"x"}`, err: "danach: leer oder radio:<Nummer>"},
		// entfernte Arten (Unwetterwarnungen, Pollenflug) aus älteren Lautsprechern, Sicherungen oder API-Aufrufen:
		// still entfernt; andere unbekannte Arten bleiben ein Fehler
		{name: "briefing alte Arten", section: "briefing", body: `{"items":[{"type":"warnings","on":true},{"type":"greeting","on":true},{"type":"pollen","on":true,"region":11}]}`,
			check: func(t *testing.T, s Settings) {
				if len(s.Briefing.Items) != 1 || s.Briefing.Items[0].Type != "greeting" {
					t.Fatalf("%+v", s.Briefing.Items)
				}
			}},
		{name: "briefing unbekannte Art", section: "briefing", body: `{"items":[{"type":"warnings"},{"type":"quatsch"}]}`, err: `Baustein 1: unbekannte Art "quatsch"`},
		{name: "briefing Sprachausgabe vor danach", section: "briefing", body: `{"tts":"x","then":"x"}`, err: "Sprachausgabe: ha, url oder leer"},
	})
}

func TestPutHAVoiceOld(t *testing.T) {
	runPutCases(t, []putCase{
		{name: "ha Adresse", section: "homeAssistant", body: `{"url":"ftp://x"}`, err: "Home Assistant: Adresse mit http:// oder https://"},
		{name: "ha bereinigt", section: "homeAssistant", body: `{"url":" http://ha:8123/// ","token":"t"}`, check: func(t *testing.T, s Settings) {
			if s.HA.URL != "http://ha:8123" || s.HA.Token != "t" {
				t.Fatalf("%+v", s.HA)
			}
		}},
		{name: "ha leer", section: "homeAssistant", body: `{"url":""}`},

		{name: "voice Standard", section: "voice", body: `{"mic":" hw:1 ","duckDB":99}`, check: func(t *testing.T, s Settings) {
			if v := s.Voice; v.Port != 10700 || v.Mode != "wake" || v.Mic != "hw:1" || v.DuckDB != 40 {
				t.Fatalf("%+v", v)
			}
		}},
		{name: "voice Port unten", section: "voice", body: `{"port":80,"mode":"button"}`, check: func(t *testing.T, s Settings) {
			if v := s.Voice; v.Port != 1024 || v.Mode != "button" {
				t.Fatalf("%+v", v)
			}
		}},
		{name: "voice Port oben", section: "voice", body: `{"port":70000}`, check: func(t *testing.T, s Settings) {
			if s.Voice.Port != 65535 {
				t.Fatalf("%+v", s.Voice)
			}
		}},
		{name: "voice zwei Wörter", section: "voice", body: `{"wakeWords":["user_mein_wort"," alexa ","alexa","okay_nabu"],"wakeOff":false}`, check: func(t *testing.T, s Settings) {
			// höchstens zwei, ohne doppelte; das Feld älterer Versionen nennt das erste eingebaute
			if v := s.Voice; !slices.Equal(v.WakeWords, []string{"user_mein_wort", "alexa"}) || v.WakeWord != "alexa" {
				t.Fatalf("%+v", v)
			}
		}},
		{name: "voice nur eigenes Wort", section: "voice", body: `{"wakeWord":"user_x","wakeWords":["user_x"]}`, check: func(t *testing.T, s Settings) {
			if v := s.Voice; v.WakeWord != "" || !slices.Equal(v.WakeWords, []string{"user_x"}) {
				t.Fatalf("ältere Version bekäme ein Wort, das sie nicht kennt: %+v", v)
			}
		}},
		{name: "voice Wort Name", section: "voice", body: `{"wakeWords":["Hey!"]}`, err: "Aktivierungswort: Name eines installierten Modells wie hey_jarvis"},
		{name: "voice Mikrofon", section: "voice", body: `{"mic":"a b"}`, err: "Mikrofon: ALSA-Gerätename wie afterparty_mic oder plughw:2,0"},
		{name: "voice Mikrofon Zeichen", section: "voice", body: `{"mic":"a;b"}`, err: "Mikrofon: ALSA-Gerätename wie afterparty_mic oder plughw:2,0"},

		// eine Version lang angenommen und ignoriert: ältere Lautsprecher kopieren den Bereich noch (peers.go)
		{name: "Feiertage ignoriert", section: "holidays", body: `{"region":"DE-BY"}`, check: func(t *testing.T, s Settings) {
			if b, _ := json.Marshal(s); strings.Contains(string(b), "olidays") {
				t.Fatalf("gespeichert: %s", b)
			}
		}},
		{name: "Feiertage unbekannt ignoriert", section: "holidays", body: `{"region":"FR"}`},
		{name: "Feiertage kaputt", section: "holidays", body: `{`, err: "unexpected EOF"},
	})
}

func TestPutUpdateSyslogMisc(t *testing.T) {
	runPutCases(t, []putCase{
		{name: "update http", section: "update", body: `{"url":"http://x"}`, err: "Release-Adresse muss mit https:// beginnen (oder ein Spiegel unter file:///data/afterparty/updates/ sein)"},
		{name: "update https", section: "update", body: `{"url":"https://x"}`},
		{name: "update leer", section: "update", body: `{}`},
		{name: "update Spiegel auf dem Gerät", section: "update", body: `{"url":"file:///data/afterparty/updates/"}`},
		{name: "update Datei woanders", section: "update", body: `{"url":"file:///etc/"}`, err: "Release-Adresse muss mit https:// beginnen (oder ein Spiegel unter file:///data/afterparty/updates/ sein)"},
		{name: "update Kanal beta", section: "update", body: `{"channel":"beta","auto":true,"autoWindow":"01:30-04:00"}`},
		{name: "update Kanal unbekannt", section: "update", body: `{"channel":"nightly"}`, err: "Kanal stable oder beta"},
		{name: "update Fenster kaputt", section: "update", body: `{"autoWindow":"25:00-04:00"}`, err: "Zeitfenster als HH:MM-HH:MM"},

		{name: "syslog Adresse nötig", section: "syslog", body: `{"enabled":true,"host":"  "}`, err: "Syslog: Adresse nötig"},
		{name: "syslog Port in Adresse", section: "syslog", body: `{"host":"a:514"}`, err: "Syslog: nur Name oder IP-Adresse, Port extra"},
		{name: "syslog Pfad", section: "syslog", body: `{"host":"a/b"}`, err: "Syslog: nur Name oder IP-Adresse, Port extra"},
		{name: "syslog IPv6", section: "syslog", body: `{"host":"[::1]","port":70000,"proto":"x"}`, check: func(t *testing.T, s Settings) {
			if v := s.Syslog; v.Host != "[::1]" || v.Port != 65535 || v.Proto != "udp" {
				t.Fatalf("%+v", v)
			}
		}},
		{name: "syslog Standard", section: "syslog", body: `{"host":" h ","proto":"tcp"}`, check: func(t *testing.T, s Settings) {
			if v := s.Syslog; v.Host != "h" || v.Port != 514 || v.Proto != "tcp" {
				t.Fatalf("%+v", v)
			}
		}},
		{name: "syslog Port unten", section: "syslog", body: `{"port":-4}`, check: func(t *testing.T, s Settings) {
			if s.Syslog.Port != 1 {
				t.Fatalf("%+v", s.Syslog)
			}
		}},

		{name: "Einrichtung", section: "setup", body: `{"done":true}`, check: func(t *testing.T, s Settings) {
			if !s.SetupDone {
				t.Fatal("setupDone fehlt")
			}
		}},
		{name: "Zeitzone", section: "timezone", body: `{"timezone":"Europe/Paris"}`, check: func(t *testing.T, s Settings) {
			if s.Timezone != "Europe/Paris" {
				t.Fatal(s.Timezone)
			}
		}},
		{name: "Zeitzone unbekannt", section: "timezone", body: `{"timezone":"Mars/Olympus"}`, err: `Zeitzone "Mars/Olympus" unbekannt`},
		{name: "Bereich unbekannt", section: "nix", body: `{}`, err: `unbekannter Bereich "nix"`},
	})
}

func TestIsHTTPURL(t *testing.T) {
	for u, want := range map[string]bool{"http://a": true, "https://a": true, "ftp://a": false, "": false, "HTTP://a": false, "webcal://a": false, " http://a": false} {
		if got := isHTTPURL(u); got != want {
			t.Errorf("isHTTPURL(%q) = %v", u, got)
		}
	}
}

func TestPutDevice(t *testing.T) {
	ta := newTestApp(t, "2026-01-05 08:00:00")
	w := &webServer{app: ta.app}
	put := func(body string) error {
		return w.putSettings("device", httptest.NewRequest(http.MethodPut, "/", strings.NewReader(body)))
	}
	if err := put(`{"name":"Küche","sendspinServer":"s","dhcpHostname":"k","bluetoothPairing":"always"}`); err != nil {
		t.Fatal(err)
	}
	d := w.device()
	if d.Name != "Küche" || d.SendspinServer != "s" || d.DHCPHostname != "k" || d.BluetoothPairing != "always" {
		t.Fatalf("%+v", d)
	}

	// ungültiger Kopplungsmodus bleibt unverändert
	if err := put(`{"bluetoothPairing":"nie"}`); err != nil {
		t.Fatal(err)
	}
	if got := w.device().BluetoothPairing; got != "always" {
		t.Fatalf("Kopplung %q", got)
	}

	// was eine Speicherung nicht schickt, bleibt (eine Seite schickt nur ihre eigenen Felder)
	if err := put(`{"name":"Bad"}`); err != nil {
		t.Fatal(err)
	}
	if d := w.device(); d.SendspinServer != "s" || d.DHCPHostname != "k" {
		t.Fatalf("fremde Felder verändert: %+v", d)
	}

	// leer geschickt = automatisch finden
	if err := put(`{"sendspinServer":""}`); err != nil {
		t.Fatal(err)
	}
	if d := w.device(); d.SendspinServer != "" || d.Name != "Bad" {
		t.Fatalf("%+v", d)
	}
}

// Neue Adresse ohne neues Geheimnis: das alte Token / Passwort gilt nicht für die neue Gegenstelle.
func TestPutWipesSecretOnNewAddress(t *testing.T) {
	put := func(ta *testApp, section, body string) {
		t.Helper()
		w := &webServer{app: ta.app}
		r := httptest.NewRequest(http.MethodPut, "/api/settings/"+section, strings.NewReader(body))
		if err := w.putSettings(section, r); err != nil {
			t.Fatal(err)
		}
	}
	ta := newTestApp(t, "2026-01-05 08:00:00")
	ta.st.Update(func(s *Settings) {
		s.HA = HASettings{URL: "http://ha:8123", Token: "geheim"}
		s.MQTT = MQTTSettings{Host: "broker", Port: 1883, User: "u", Pass: "pw"}
	})
	put(ta, "homeAssistant", `{"url":"http://ha:8123","ttsEngine":"tts.x"}`)
	put(ta, "mqtt", `{"host":"broker","port":1883,"user":"u"}`)
	if s := ta.st.Snapshot(); s.HA.Token != "geheim" || s.MQTT.Pass != "pw" {
		t.Fatalf("gleiche Adresse: Token %q, Passwort %q", s.HA.Token, s.MQTT.Pass)
	}
	put(ta, "homeAssistant", `{"url":"http://evil:8123"}`)
	put(ta, "mqtt", `{"host":"evil","port":1883,"user":"u"}`)
	if s := ta.st.Snapshot(); s.HA.Token != "" || s.MQTT.Pass != "" {
		t.Fatalf("neue Adresse: Token %q, Passwort %q", s.HA.Token, s.MQTT.Pass)
	}
	ta.st.Update(func(s *Settings) { s.MQTT = MQTTSettings{Host: "broker", Port: 1883, Pass: "pw"} })
	put(ta, "mqtt", `{"host":"broker","port":8883}`)
	if s := ta.st.Snapshot(); s.MQTT.Pass != "" {
		t.Fatalf("neuer Port: Passwort %q", s.MQTT.Pass)
	}
}

// Gleiche Adresse, aber schwächere Verbindung (TLS aus, Zertifikat nicht prüfen, http statt https) oder anderer
// Benutzer: das gespeicherte Geheimnis ginge ungeschützt oder an ein anderes Konto, also verwerfen.
func TestPutWipesSecretOnWeakerConnection(t *testing.T) {
	broker := MQTTSettings{Host: "broker", Port: 8883, User: "u", Pass: "pw", TLS: true}
	for _, c := range []struct{ name, body string }{
		{"TLS aus", `{"host":"broker","port":8883,"user":"u","tls":false}`},
		{"Zertifikat nicht prüfen", `{"host":"broker","port":8883,"user":"u","tls":true,"insecure":true}`},
		{"anderer Benutzer", `{"host":"broker","port":8883,"user":"x","tls":true}`},
	} {
		ta := newTestApp(t, "2026-01-05 08:00:00")
		ta.st.Update(func(s *Settings) { s.MQTT = broker })
		w := &webServer{app: ta.app}
		if err := w.putSettings("mqtt", httptest.NewRequest(http.MethodPut, "/api/settings/mqtt", strings.NewReader(c.body))); err != nil {
			t.Fatal(err)
		}
		if p := ta.st.Snapshot().MQTT.Pass; p != "" {
			t.Errorf("mqtt %s: Passwort %q behalten", c.name, p)
		}
	}
	ta := newTestApp(t, "2026-01-05 08:00:00")
	ta.st.Update(func(s *Settings) { s.MQTT = broker })
	w := &webServer{app: ta.app}
	w.putSettings("mqtt", httptest.NewRequest(http.MethodPut, "/api/settings/mqtt", strings.NewReader(`{"host":"broker","port":8883,"user":"u","tls":true,"discovery":"x"}`)))
	if p := ta.st.Snapshot().MQTT.Pass; p != "pw" {
		t.Errorf("mqtt gleiche Verbindung: Passwort %q", p)
	}

	ta.st.Update(func(s *Settings) { s.HA = HASettings{URL: "https://ha:8123", Token: "geheim"} })
	w.putSettings("homeAssistant", httptest.NewRequest(http.MethodPut, "/api/settings/homeAssistant", strings.NewReader(`{"url":"http://ha:8123"}`)))
	if tok := ta.st.Snapshot().HA.Token; tok != "" {
		t.Errorf("ha https -> http: Token %q behalten", tok)
	}
}

// Name im Netz: nur Buchstaben, Ziffern und Bindestrich (RFC 1123), sonst klare Ablehnung; nichts wird gespeichert.
func TestPutDeviceHostname(t *testing.T) {
	ta := newTestApp(t, "2026-01-05 08:00:00")
	w := &webServer{app: ta.app}
	put := func(body string) error {
		return w.putSettings("device", httptest.NewRequest(http.MethodPut, "/", strings.NewReader(body)))
	}
	for _, ok := range []string{"studio-speaker", "Kueche2", "a", strings.Repeat("x", 63)} {
		if err := put(`{"dhcpHostname":"` + ok + `"}`); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"Studio Speaker", "küche", "-studio", "studio-", "studio.speaker", "studio_speaker", strings.Repeat("x", 64)} {
		err := put(`{"name":"Neu","dhcpHostname":"` + bad + `"}`)
		if err == nil || !strings.Contains(english(err), "letters, digits and hyphens") {
			t.Errorf("%q angenommen: %v", bad, englishErr{err})
		}
	}
	if d := w.device(); d.DHCPHostname != strings.Repeat("x", 63) || d.Name == "Neu" {
		t.Fatalf("trotz Fehler gespeichert: %+v", d)
	}
}

func TestValidHostname(t *testing.T) {
	if !validHostname("invoke-2") || validHostname("") || validHostname("a b") {
		t.Fatal("validHostname")
	}
}
