# Home Assistant

Afterparty bringt eine eigene Integration für Home Assistant mit (`custom_components/afterparty`, ab Home Assistant
2024.11). Sie spricht direkt mit der Web-API des Lautsprechers ([API.md](API.md)) und bekommt Änderungen sofort über den
Ereignisstrom `/api/events` (kein Polling).

## Installieren

**HACS:** HACS > Integrationen > Menü > *Benutzerdefinierte Repositories* >
`https://github.com/framefilter/afterparty`, Typ *Integration*. Danach „Afterparty“ installieren und Home Assistant neu
starten. Die Integration liegt im Repository unter `custom_components/afterparty`. HACS lädt nur aus öffentlichen
Repositories; solange das Repository privat ist, geht es nur von Hand.

**Von Hand:** den Ordner `custom_components/afterparty` nach `<config>/custom_components/afterparty` kopieren und Home
Assistant neu starten.

## Einrichten

1. Am Lautsprecher **HTTPS** einschalten (**System > HTTPS**): Die Integration verbindet sich nur über https, damit der
   API-Schlüssel nicht im Klartext durchs Netz geht.
2. Am Lautsprecher im Bereich **Home Assistant** (Karte *API-Schlüssel*) einen Schlüssel mit Bereich **full** erstellen (`lf_...`). Er wird nur
   einmal angezeigt. Ein Schlüssel mit Bereich `read` wird abgelehnt, weil die Integration auch steuert.
3. Home Assistant findet den Lautsprecher per Zeroconf (`_afterparty._tcp`) und zeigt ihn unter *Einstellungen > Geräte &
   Dienste* als gefunden an. Nur noch den Schlüssel eingeben.
4. Ohne Erkennung: *Integration hinzufügen > Afterparty*, Adresse (z. B. `kueche.lan` oder `https://192.168.1.23`) und
   Schlüssel eingeben.

Zertifikat: Das eigene, selbst signierte Zertifikat des Lautsprechers heftet die Integration beim ersten Kontakt an
(SHA-256 im Eintrag, am Lautsprecher unter System > HTTPS zu sehen); ein Zertifikat von Let's Encrypt prüft sie wie
üblich. Zeigt der Lautsprecher später ein anderes Zertifikat, verbindet sie sich nicht und fragt nach (Neu-Anmeldung mit
dem neuen Fingerabdruck zum Vergleichen). Ein Eintrag mit `http://` lädt nicht; Home Assistant meldet das unter
*Reparaturen*: HTTPS einschalten und den Eintrag über *Neu konfigurieren* auf `https://` umstellen.

Ändert sich die IP-Adresse, übernimmt die Integration sie **nicht** aus der Zeroconf-Erkennung (jedes Gerät im Netz
kann eine solche Anzeige senden und bekäme sonst den Schlüssel); sie meldet die neue Adresse unter *Reparaturen*. Die
Adresse ändert man über *Neu konfigurieren*. Am besten bekommt der Lautsprecher im Router eine feste Adresse. Wird der
Schlüssel gelöscht, fragt Home Assistant nach einem neuen. Ist der Lautsprecher nicht erreichbar, sind seine Entitäten „nicht verfügbar“; die
Integration verbindet sich selbst wieder (2 bis 60 s Abstand).

## Entitäten

| Entität | Inhalt |
|---|---|
| `media_player` | Zustand (spielt, pausiert, puffert, bereit), Lautstärke, Stumm, Titel/Interpret der aktiven Quelle, Senderliste als Quellen, Stopp, Medien durchsuchen (Audio aus den Medienquellen von Home Assistant), `play_media` als Webradio-Stream oder als Durchsage (`announce: true`, z. B. für TTS) |
| `button` | Briefing, Zuhören (Sprachassistent), Alles stoppen, Gong |
| `sensor` | SoC-Temperatur, WLAN-Signal (Diagnose), nächster Wecker (Zeitpunkt), aktive Quelle, Sprachassistent (Zustand), zuletzt gehört (Diagnose) |
| `switch` | Mikrofon des Sprachassistenten (an = nicht stumm) |

## Aktionen (Dienste)

Alle mit einem Afterparty-`media_player` als Ziel:

- `afterparty.announce`: Durchsage über der Musik, `url` (auch `media-source://...`) oder `tone` (`chime`, `bell`,
  `beep`), optional `volume` (%).
- `afterparty.action`: eine Aktion wie bei der Tastenbelegung, z. B. `radio_next`, `sleep_toggle`, `alarm_snooze`
  (Liste in [API.md](API.md#playback-and-control)).
- `afterparty.briefing`: startet das Briefing.

```yaml
action: afterparty.announce
target:
  entity_id: media_player.kuche
data:
  tone: bell
  volume: 40
```

## Verhältnis zur MQTT-Erkennung

Die MQTT-Erkennung (Weboberfläche > Home Assistant) bleibt unverändert und kann parallel laufen. Sie liefert einzelne
Entitäten (Lautstärke als Zahl, Leuchtring als Licht und Tasten-Ereignisse – nur bei Geräten, die sie haben –, Timer ...) und braucht einen MQTT-Broker. Diese
Integration braucht keinen Broker und bringt einen echten `media_player`: TTS und Durchsagen aus Automationen,
Medienbrowser, Senderauswahl und die Media-Karte im Dashboard. Wer beides nutzt, bekommt zwei Geräte für denselben
Lautsprecher.

## ESPHome statt Integration und Wyoming

Alternativ bindet Home Assistant den Lautsprecher wie seine eigenen Sprachgeräte über die Integration **ESPHome** an
(Bereich Home Assistant > Karte *Anbindung* > *Home Assistant nutzt*: ESPHome). Der Lautsprecher spricht dann die ESPHome-API
(Port 6053, nur verschlüsselt) und meldet sich per Zeroconf als `_esphomelib._tcp`. In Home Assistant das gefundene
Gerät hinzufügen (oder von Hand: Adresse des Lautsprechers, Port 6053) und den Schlüssel eintragen, den *ESPHome-Schlüssel
zeigen* anzeigt. Es gilt dieselbe erlaubte Adresse von Home Assistant wie unten; ohne sie bleibt der Port zu.

Das Gerät bringt: Mediaplayer (Lautstärke, Stumm, Play/Pause/Stop, Medien und Durchsagen; Home Assistant liefert sie als
FLAC), Sprachassistent (Aktivierungswort immer auf dem Lautsprecher, Auswahl „Aktivierungswort“ in Home Assistant,
Timer, Durchsagen, Rückfragen), Sender-Auswahl, Auswahl „Start-up sound“ (Startklang, wo es ihn gibt: Chime, Original,
Off, Own sound), Mikrofon- und Kopplungs-Schalter, Bluetooth-Schalter (wo es Bluetooth gibt), Leuchtring als Licht,
Schlummertimer, Firmware-Update (Update-Entität, Auswahl „Update channel“, Schalter „Install updates automatically“,
Knopf „Check for updates“, Sensor „Update status“),
Sensoren (WLAN-Signal, Temperatur, aktive Quelle, nächster Wecker) und Knöpfe (Briefing, Alles stoppen, Gong, Zuhören,
Wecker aus/schlummern, Timer aus, Neustart). Solange ESPHome gewählt ist, sind die Afterparty-Integration (API-Schlüssel)
und Wyoming aus; MQTT bleibt. Erst das ESPHome-Gerät in Home Assistant einrichten, dann die alten Integrationen
entfernen.

Antworten und Durchsagen spielen nacheinander, nie gleichzeitig: Eine Durchsage während der Antwort folgt ihr (Gong und
Text zusammen). Das Ende jeder Ausgabe meldet der Lautsprecher wie ein ESPHome-Gerät, der Satellit geht dann von
„antwortet“ auf „bereit“. Das Aktivierungswort während einer Durchsage beendet sie und hört zu; während ein Timer
klingelt, stoppt es nur den Timer.

## Sprachassistent (Wyoming)

Der Sprach-Satellit ist davon getrennt. Sobald der Sprachassistent am Lautsprecher eingeschaltet ist, meldet er sich per
Zeroconf als `_wyoming._tcp` (Port 10700). In Home Assistant die gefundene Integration **Wyoming Protocol** hinzufügen
(oder von Hand: Adresse des Lautsprechers, Port 10700) und dem Satelliten unter *Einstellungen > Sprachassistenten* eine
Assist-Pipeline zuweisen. Vorher am Lautsprecher unter *Adresse von Home Assistant (IP)* die IP-Adresse von Home
Assistant eintragen: Wyoming kennt keine Anmeldung, deshalb nimmt der Lautsprecher nur von dieser Adresse Verbindungen
an, und nur eine zur Zeit. Bleibt das Feld leer, gilt die IP-Adresse aus der URL von Home Assistant (Reiter Home Assistant);
steht dort ein Name, ermittelt der Knopf „Ermitteln“ die Adresse zum Übernehmen (der Lautsprecher
löst Namen dafür nie selbst auf). Ohne beides bleibt der Port zu. Beides lässt sich nur angemeldet im Browser setzen, nie mit einem API-Schlüssel. Solange das Mikrofon Ton schickt, leuchtet eine LED des
Rings.

Zuhören, drei Arten:

- **Aktivierungswort auf dem Lautsprecher** (`local`): Der Lautsprecher erkennt das Wort selbst (microWakeWord, „Hey
  Jarvis“, „Okay Nabu“ oder ein eigenes Modell; bis zu zwei Wörter zugleich). Bis dahin bleibt der Ton auf dem Gerät; nach dem Wort klingt ein kurzer Ton, und nur die
  folgende Frage geht an Home Assistant (bis der Text erkannt ist, höchstens 20 s). Home Assistant braucht dafür keinen
  Dienst für Aktivierungswörter: Die Pipeline beginnt bei der Spracherkennung. Rechenlast auf dem Invoke: wenige Prozent
  eines Kerns.
- **Aktivierungswort in Home Assistant** (`wake`): Der Lautsprecher schickt dauernd Ton, das Wort erkennt ein Dienst in
  Home Assistant (z. B. openWakeWord). Ohne diesen Dienst meldet Home Assistant „No wake word engine“.
- **Nur nach Tastendruck** (`button`). Die Sensoren „Sprachassistent“ und „Zuletzt gehört“ sowie der Mikrofon-Schalter dieser
Integration zeigen bzw. steuern seinen Zustand.
