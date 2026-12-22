<p align="center"><img src="icon.svg" alt="Afterparty" width="96" height="96"></p>

# Afterparty

_Macht aus einem kleinen Rechner mit Lautsprecher einen Smartspeaker_

## Woher das kommt

Afterparty ist aus [Leuchtfeuer](https://github.com/shrippen/leuchtfeuer) von shrippen entstanden. Erst deren Arbeit
am Zurückverfolgen und an der Firmware hat diese Lautsprecher überhaupt nutzbar gemacht, und alles hier baut darauf
auf. Danke dafür.

Dieser Fork geht in eine andere Richtung: zuerst ein Sprachsatellit für Home Assistant, dazu Härtung. Er ist kein
Ersatz für das Original und keine Kritik daran. Wer das Original möchte, nimmt Leuchtfeuer. Was von hier zum Original
passt, darf gern dorthin zurückfließen, und Verbesserungen aus Leuchtfeuer sind hier ebenso willkommen.

Afterparty beruht auf Leuchtfeuer v1.0.4 und ist nicht mit dessen Autor verbunden und nicht von ihm unterstützt. Was
dieser Fork anders macht und warum: [FORK_NOTES.md](../FORK_NOTES.md). Seine Releases sind mit dem eigenen Schlüssel
signiert ([release-key.pub](release-key.pub)): Lautsprecher mit Afterparty nehmen nur Pakete von Afterparty an,
Lautsprecher mit Leuchtfeuer weiter die von Leuchtfeuer. Probleme mit Afterparty bitte
[hier](https://github.com/framefilter/afterparty/issues) melden, nicht beim Original.

### Nachprüfen

Die Geschichte dieses Repositorys beginnt mit der Geschichte des Originals, unverändert: dessen Commits bis zum Tag
`v1.0.4` (Commit `77e4cdb`) behalten ihre ursprünglichen Kennungen und Autoren. Alles, was Afterparty geändert hat,
kommt nach diesem Tag, als Folge von Commits, die je eine Sache tun und sagen, warum. So prüft man die Basis und liest
jede Änderung:

```sh
git remote add upstream https://github.com/shrippen/leuchtfeuer
git fetch upstream --tags
git rev-parse v1.0.4^{commit}          # 77e4cdb..., der Release-Tag des Originals
git merge-base --is-ancestor v1.0.4 main && echo "main baut auf v1.0.4 auf"
git log --reverse v1.0.4..main          # jede Änderung seitdem, älteste zuerst; mit -p samt Diffs
git diff v1.0.4 main --stat             # alle Unterschiede zu v1.0.4, Datei für Datei
```

Die Folge wurde für die Durchsicht aus der Arbeitsgeschichte des Forks zusammengestellt; die Commits dazwischen wurden
deshalb nicht einzeln gebaut und getestet, getestet ist der Stand am Ende der Folge. Spätere Änderungen sind einfache
Commits obendrauf.

Afterparty macht aus jedem kleinen Linux-Rechner mit Lautsprecher einen **Netzwerk- und Smartspeaker**: einen Raspberry Pi
mit Sound-HAT, einen Mini-PC am HiFi-Verstärker oder einen Smartspeaker, den der Hersteller aufgegeben hat, wie den
**Harman Kardon Invoke**. Der gemeinsame Teil (Empfänger, Weboberfläche, Wecker, Home Assistant) ist überall gleich; was ein
Gerät zusätzlich hat (Tasten, einen Leuchtring, einen eigenen Verstärker), kommt von seinem **Zielgerät**.
[English](../README.md)

| Zielgerät | Gerät | Anleitung |
|---|---|---|
| `generic` | jedes Linux mit systemd und ALSA: Raspberry Pi, Mini-PC, alter Laptop | [INSTALL.de.md](INSTALL.de.md) |
| `invoke` | Harman Kardon Invoke (der aufgegebene Cortana-Lautsprecher): Drehrad, Tasten, Leuchtring, Mikrofone | [INVOKE.de.md](INVOKE.de.md) |

Ein weiteres Gerät mit eigener Hardware: [TARGETS.md](TARGETS.md) (englisch).

## Empfänger

Nach der Installation erscheint das Gerät unter seinem Namen in:

| Was | Wie | Hinweise |
|---|---|---|
| **Spotify Connect** | [librespot](https://github.com/librespot-org/librespot) | braucht ein Spotify-Premium-Konto |
| **UPnP / DLNA-Renderer** | [gmrender-resurrect](https://github.com/hzeller/gmrender-resurrect) | z. B. mit Symfonium, BubbleUPnP, foobar2000 |
| **Sendspin** (Music Assistant) | [sendspin-cli](https://github.com/Sendspin/sendspin-cpp-cli) (sendspin-cpp) oder [sendspin-go](https://github.com/Sendspin/sendspin-go) | auf dem Invoke mit gesetztem `SENDSPIN_SERVER` sendspin-cli (aktuelles Protokoll, verschlüsselt), sonst sendspin-go („Legacy“-Dialekt, unverschlüsselt) |
| **AirPlay** (AirPlay 1) | [shairport-sync](https://github.com/mikebrady/shairport-sync) | iPhone, iPad, Mac; AirPlay 2 wird nicht unterstützt (Multiroom: Snapcast oder Sendspin) |
| **Google Cast** (Audio) | eigene Empfänger-Nachbildung (`src/castrecv`) | nur für Sender ohne Geräteprüfung durch Google: Music Assistant, Home Assistant, VLC, pychromecast. **Nicht** YouTube / Spotify-Cast / Chrome-Tab. Anfangs aus: Jeder im LAN kann ihn ohne Anmeldung steuern |
| **Snapcast** (optional) | [snapclient](https://github.com/badaix/snapcast) | Multiroom synchron mit anderen Snapcast-Lautsprechern; anfangs aus, braucht deinen snapserver |
| **Bluetooth-A2DP-Empfänger** | BlueZ + bluez-alsa + eigener Agent (`src/btagent`) | Kopplungsfenster aus der Weboberfläche, aus Home Assistant oder per Taste; merkt sich Kopplungen, Handy-Lautstärke bleibt synchron |
| **Tidal Connect** (optional, nur ARM) | proprietäres iFi-Programm | **nicht für dein Gerät lizenziert**, kann gesperrt werden – nur auf Wunsch, nie in einem Paket: Invoke siehe [INVOKE.de.md](INVOKE.de.md#risiken), sonst als Modul, siehe [INSTALL.de.md](INSTALL.de.md) |

Der Ton kann auch an eine andere Soundkarte (HDMI, USB) oder einen **Bluetooth-Lautsprecher** gehen (Einstellungen > Ausgabe).

## Weboberfläche

Port 80 auf dem Invoke, sonst 8080; optional HTTPS, helles und dunkles Design, Englisch/Deutsch, live
aktualisiert. Beim ersten Start fragt eine **Einrichtung** nach Passwort, Anbindung an Home Assistant, Name und Raum.

- **Läuft gerade** (Titel und Interpret von Spotify, AirPlay, Bluetooth, Cast, Webradio) und Lautstärke
- **Webradio** mit **Sendersuche** (radio-browser.info) und Lieblingssendern auf Tasten
- **Wecker** (Anstieg, Schlummern, Radio, Signalton oder jede Stream-Adresse, nicht an Feiertagen, einmal aussetzen,
  Ausblenden), **Timer** und ein **Schlummertimer**
- ein **Morgen-Briefing**: Begrüßung, Wetter, Unwetterwarnungen, Pollenflug, Kalender (ICS, auch Müllabfuhr), Nachrichten
  wie die *tagesschau in 100 Sekunden*, Vorlagen aus Home Assistant; gesprochen über die Sprachausgabe von Home Assistant;
  auch als Weckton
- **Klang** (Bass, Höhen, Loudness, Nachtmodus, wirkt sofort) und eine **Raumkorrektur**, mit dem Handy gemessen
- eine **Quellen-Regel** (die neueste Quelle spielt, die anderen blenden aus und pausieren), **Lautstärkegrenzen** und ein
  **Pegelausgleich** je Quelle
- **Durchsagen** über die Musik (Sprachausgabe, Türklingel)
- **Home Assistant**: die Anbindung über **ESPHome** (wie andere Sprachgeräte), MQTT-Erkennung (Lautstärke, Stumm,
  Webradio, Bluetooth-Kopplung, Timer, Wecker-Tasten, Durchsagen, Läuft gerade, Sensoren), eine
  [eigene Integration](HOMEASSISTANT.md) mit echtem Mediaplayer und ein **Sprach-Satellit** für Assist (Wyoming,
  optional, mit Mikrofon)
- der **WLAN-Wächter** (misst die echte Verbindungsqualität und wechselt zu einem besseren Access Point desselben Netzes)
- **Dienste an/aus**, **Sichern und Wiederherstellen**, ein **Diagnosepaket**, **signierte Updates mit automatischem Rückfall**
- eine Übersicht **anderer Afterparty** (Einstellungen kopieren, Updates anstoßen)
- **API-Schlüssel**, **SSH-Schlüssel**, **Prometheus-Metriken**, ein **Live-Protokoll**, Weitergabe an **Syslog**
- **Klänge**: die Töne von Afterparty durch eigene Dateien ersetzen

Auf Geräten mit diesen Erweiterungen außerdem: **Tastenbelegung** (jede Taste, per Drücken angelernt), der **Leuchtring**
(Visualizer, Lampe, Lichtwecker, Timer-Fortschritt, als Licht in Home Assistant) und die **eigenen Klänge** des Geräts.

Die Weboberfläche schickt strenge Sicherheits-Header und prüft die Herkunft jeder Anfrage. Streams verbinden sich von
selbst neu; fällt der Sender eines Weckers aus, klingelt der eingebaute Ton. Ein optionaler **Hardware-Watchdog** startet
ein hängendes Gerät neu. API: [API.md](API.md) (englisch).

**Kein Ziel:** ein Cloud-Sprachassistent. Der optionale Sprach-Satellit reicht nur das Mikrofon an das eigene Home Assistant
weiter.

## Funktionsweise (kurz)

Ein kleiner Überwacher (`hook.sh`, gestartet von systemd oder vom Startvorgang des Geräts) startet und beobachtet die
Empfänger, richtet Firewall und SSH ein, wo das Zielgerät es will, und stellt die Uhr. **afterpartyd** liefert
Weboberfläche und API und kümmert sich um Wecker, Timer, Briefing, Home Assistant und Lautstärke. Alle Quellen spielen in
**eine ALSA-Tonkette** mit Reglern je Quelle, dem Klang-Plugin und dem Visualizer-Abgriff, die am Ausgang des Geräts endet.
Einzelheiten: [ARCHITECTURE.md](ARCHITECTURE.md) (englisch).

## Installation

Dieser Abschnitt bringt einen **Harman Kardon Invoke** vom Werkszustand bis zum Lautsprecher in Home Assistant. Für
jeden anderen Linux-Rechner siehe [Jedes Linux](#jedes-linux) am Ende dieses Abschnitts. Einzelheiten zu jedem Schritt
stehen in [INVOKE.de.md](INVOKE.de.md).

> **Noch nicht getestet.** Die Erstinstallation ist noch nicht auf einem Invoke ab Werk gelaufen: Flashen (Schritt 3),
> `scripts/wifi-setup.sh` und der erste Lauf des Installers über adb (Schritt 4) sind umgesetzt und durchgesehen, aber
> niemand hat sie an einem neuen Lautsprecher von vorn bis hinten ausgeführt. An einem echten Lautsprecher gelaufen
> sind der Update-Weg von `install.sh` und Updates eines laufenden Lautsprechers. Flashen kann den Lautsprecher
> unbrauchbar machen: [INVOKE.de.md](INVOKE.de.md) vorher einmal ganz lesen und in Schritt 3 die Sicherung anlegen.

### Was du brauchst

- Einen Harman Kardon Invoke, ein USB-Kabel für seinen Service-Anschluss und eine Büroklammer für das Reset-Loch.
- Einen Linux-PC mit `adb`, `docker`, `go` (1.22 oder neuer; die festgelegte Toolchain holt es selbst), `curl`, `git`,
  `unzip`, `python3`, `socat`, `telnet`, `ssh` und `gh` (GitHub-CLI, nur zum Laden der Firmware-Dateien).
- Ein 2,4-GHz-WLAN mit WPA2 und Home Assistant mit seiner ESPHome-Integration (eingebaut).
- Zugang zum Repository: Es ist vorerst privat.

### 1. Code holen

```sh
git clone https://github.com/framefilter/afterparty.git && cd afterparty
```

Veröffentlichte Release-Pakete gibt es noch nicht. Releases werden offline mit dem Schlüssel von Afterparty gebaut und
signiert ([RELEASE.md](../RELEASE.md)) und kommen erst auf GitHub, wenn das Repository öffentlich ist; `./install.sh
--prebuilt` findet also vorerst nichts. Die Programme selbst bauen (Schritt 2). Ein signiertes Paket, das man bekommen
hat, geht auch: `./install.sh --package DATEI`, seine `.sig` daneben.

### 2. Bauen

```sh
./build.sh --no-tidal       # alle Programme für den Invoke nach build/; Docker und Go, beim ersten Mal 20-60 Minuten
```

`--no-tidal` lässt Tidal Connect weg, das für diesen Lautsprecher nicht lizenziert ist (siehe
[Risiken](INVOKE.de.md#risiken)). Ohne diesen Schritt bietet `install.sh` das Bauen an.

### 3. Lautsprecher sichern und flashen (einmal)

Flash-Modus, Sicherung und Flashen stehen Schritt für Schritt in [INVOKE.de.md](INVOKE.de.md), Teile 0 bis 3. Die
Befehle der Reihe nach:

```sh
./scripts/fetch.sh          # Flashwerkzeug des Herstellers und das geroottete Abbild „StockRoot“ (coggy9/HKHacking) nach firmware/
sudo cp tools/99-invoke-marvell.rules /etc/udev/rules.d/ && sudo udevadm control --reload && sudo udevadm trigger
tools/usb-ramboot.sh backup         # dann den Lautsprecher in den Flash-Modus bringen; startet aus dem RAM, der Flash bleibt unberührt
scripts/nand-backup.sh              # in einem zweiten Terminal: jede Partition zweimal, dann der ganze Chip, nach backup/<zeit>/
python3 scripts/verify-backup.py backup/<zeit>
tools/usb-flash.sh                  # wieder in den Flash-Modus
tools/uboot-send.sh "l2nand -m 83"  # schreibt StockRoot; l2nand nie ohne -m
```

`backup/<zeit>/` an zwei Orten aufbewahren und nie weitergeben: Darin stehen die eigenen Schlüssel und die Kalibrierung
des Lautsprechers, die es sonst nirgends gibt. Danach den Lautsprecher aus- und wieder einschalten. Er öffnet einen
unverschlüsselten Zugangspunkt `HK Invoke_XXXXXX`; den PC damit verbinden und den Lautsprecher ins eigene WLAN bringen:

```sh
scripts/wifi-setup.sh "<deine SSID>" --pass-file DATEI    # Passphrase aus der ersten Zeile von DATEI
```

Den PC wieder ins eigene Netz bringen und die Adresse des Lautsprechers im Router nachsehen. `adb connect <ip>:5555 &&
adb shell id` muss `uid=0(root)` ausgeben.

### 4. Afterparty installieren

```sh
./install.sh
```

Der Installer fragt nach der Adresse des Lautsprechers und deinem SSH-Schlüssel und erklärt jeden Schritt. Auf einem
frisch geflashten Lautsprecher verbindet er sich über adb, richtet SSH (nur mit Schlüssel) und den Autostart ein,
kopiert die Programme, schließt adb endgültig, startet den Lautsprecher neu und prüft das Ergebnis
(`scripts/verify-install.sh`). Er fragt auch nach einem Web-Passwort; ohne eines denkt er sich eines aus und zeigt es
am Ende einmal an. Ohne Rückfragen: `./install.sh --non-interactive --ip <ip> --key ~/.ssh/id_ed25519.pub --no-tidal`
(Web-Passwort aus einer Datei: `--web-password-file DATEI`). Ab dann vertraut der Lautsprecher dem Update-Schlüssel von
Afterparty (`docs/release-key.pub`).

### 5. Über ESPHome mit Home Assistant verbinden

1. `http://<lautsprecher-ip>/` öffnen und anmelden. Eine Einrichtungskarte fragt, wie Home Assistant verbunden wird
   (**ESPHome** wählen), nach Name und Raum, und nach einem neuen Passwort, solange der Lautsprecher noch das
   voreingestellte hat. Danach die Seite **Home Assistant** öffnen.
2. Dort unter **Sprachassistent (Assist)** die **Adresse von Home Assistant (IP)** eintragen und speichern. Solange sie
   fehlt, bleibt der ESPHome-Port zu. Für Sprache außerdem **Aktiv** einschalten und das Mikrofon `afterparty_mic`
   wählen.
3. **ESPHome-Schlüssel zeigen** drücken und den Schlüssel kopieren.
4. In Home Assistant erscheint der Lautsprecher unter *Einstellungen > Geräte & Dienste* als gefundenes ESPHome-Gerät.
   Wenn nicht, die Integration **ESPHome** von Hand mit der Adresse des Lautsprechers und Port 6053 hinzufügen. Den
   Schlüssel eintragen.

Afterparty braucht keine Home-Assistant-Aktionen vom Gerät; die ESPHome-Option, die sie erlaubt, kann aus bleiben.
Mehr: [HOMEASSISTANT.md](HOMEASSISTANT.md).

### Wechsel von Leuchtfeuer

Auf einem Invoke mit Leuchtfeuer den Installer von Afterparty aus deinem Klon starten, mit dem SSH-Schlüssel, der am
Lautsprecher schon geht, und dem Update-Schlüssel von Afterparty:

```sh
./install.sh --ip <ip> --key ~/.ssh/id_ed25519.pub --update-key docs/release-key.pub
```

Er aktualisiert über SSH. Zuerst verschiebt er `/data/leuchtfeuer` nach `/data/afterparty`, mit den Einstellungen,
Kopplungen, der Spotify-Anmeldung und den Schlüsseln; ein Stromausfall während des Umzugs wird beim nächsten Start zu
Ende gebracht. Ab dann nimmt der Lautsprecher nur noch Pakete von Afterparty an. Der Update-Knopf in der Weboberfläche
von Leuchtfeuer kann diesen Wechsel nicht: Er nimmt nur Pakete von Leuchtfeuer.

In Home Assistant den Lautsprecher über ESPHome (Schritt 5) oder mit der eigenen Integration von Afterparty
([HOMEASSISTANT.md](HOMEASSISTANT.md)) hinzufügen, danach die Integration von Leuchtfeuer entfernen. Der Lautsprecher
zieht seine alten MQTT-Entitäten zurück und meldet neue an; Automationen, die sie nutzen, also prüfen.

Der Umzug ist von der Testsuite abgedeckt und lief auf einem Lautsprecher mit einem früheren Release von Afterparty,
aber noch nicht von einer Installation von Leuchtfeuer aus. Auf einem Linux-Rechner gibt es den Umzug nicht:
`leuchtfeuer.service` stoppen und abschalten, Afterparty wie unten installieren und die Einstellungen mit einer
Sicherung aus der alten Weboberfläche übernehmen, in der neuen wiederhergestellt. Danach prüfen, dass `UPDATE_PUBKEY`
in `/opt/afterparty/config` der Schlüssel von Afterparty ist. Auch dieser Weg ist nicht getestet.

### Später aktualisieren

```sh
git pull && ./build.sh --no-tidal && ./install.sh --ip <ip> --key ~/.ssh/id_ed25519.pub
```

Es werden nur geänderte Dateien gesendet, die Einstellungen auf dem Lautsprecher bleiben. Ein signiertes Paket kann
auch mit `scripts/rollout.sh --package <paket> --key ~/.ssh/id_ed25519.pub <ip>` auf einen oder mehrere Lautsprecher
gehen. Fällt nach einem Update binnen 10 Minuten ein Dienst immer wieder aus, geht der Lautsprecher von selbst auf die
vorige Fassung zurück. Die Release-Prüfung in der Weboberfläche ist aus, solange die config nicht `UPDATE_CHECK="on"`
sagt; sie sieht bei den Releases von Afterparty auf GitHub nach, von denen es noch keine gibt.

### Jedes Linux

Raspberry Pi, Mini-PC oder alter Laptop mit systemd und ALSA; alles Weitere steht in [INSTALL.de.md](INSTALL.de.md):

```sh
git clone https://github.com/framefilter/afterparty.git && cd afterparty
tools/build-generic.sh arm64 && tools/make-release.sh --target generic --arch arm64
# auf dem Gerät, mit dem Paket aus dist/:
mkdir ap && tar -xzf afterparty-*-generic-arm64.tar.gz -C ap && sudo sh ap/setup.sh --name Küche
sudo apt install alsa-utils librespot shairport-sync gmediarender     # die gewünschten Empfänger
```

Danach `http://<gerät>:8080/` öffnen. Zum Aktualisieren ein neueres Paket bauen und dessen `setup.sh` noch einmal
ausführen.

## Entwicklung

- Tests ohne Gerät: `tests/run.sh` (Go mit Race-Detector, Shell, Klang-Plugin, Weboberfläche, Home-Assistant-Integration;
  zuerst die Grenzen der Struktur, `tools/structure-check.py`). Auf einem Gerät: `scripts/smoke.sh`.
- Die CI genau wie auf GitHub, im selben festen Image: `tools/ci-local.sh` (mit `sendspin` dazu der Bau von
  sendspin-cli und seine Tests unter qemu). Wie die Pipeline arbeitet: FORK_NOTES.md, Abschnitt "CI".
- Demo-Modus für Screenshots (ohne Gerät, Demodaten „Studio Weber“): `demo/start.sh`.
- Releases: ein Paket je Zielgerät, offline mit dem Schlüssel von Afterparty signiert; die Schritte stehen in
  [RELEASE.md](../RELEASE.md).

## Rechtliches

- Die Empfänger (librespot, gmrender-resurrect, sendspin-cli, sendspin-go, shairport-sync, snapclient, BlueZ,
  bluez-alsa, …) behalten ihre eigenen Lizenzen; auf dem Invoke holt `build.sh` die genauen Quellen per Tag oder
  Commit, sonst kommen sie aus deiner Distribution.
- Der Cast-Empfänger ist eine **eigenständige Nachbildung** des Cast-Protokolls, keine Google-Software.
- Sendspin: Auf dem Invoke verbindet sich mit gesetztem `SENDSPIN_SERVER` sendspin-cli (sendspin-cpp, aktuelles
  Protokoll, verschlüsselt); sonst sendspin-go im Legacy-Dialekt (unverschlüsselt), dazu zeigt Music Assistant
  einen Hinweis.
- Release-Pakete enthalten keine Hersteller-Firmware und kein Tidal; Updates aus der Weboberfläche werden nur mit gültiger
  Ed25519-Signatur (`UPDATE_PUBKEY`) angenommen, ein fehlerhaftes Update wird zurückgenommen.
- Invoke: Flashen kann den Lautsprecher unbrauchbar machen, und Tidal Connect ist für ihn nicht lizenziert – siehe
  [INVOKE.de.md](INVOKE.de.md#risiken).

## Lizenz

MIT, siehe [LICENSE](../LICENSE) (Urheberrecht des ursprünglichen Autors; die Änderungen des Forks stehen unter
derselben Lizenz). Mitgelieferte Programme Dritter: [THIRD_PARTY.md](../THIRD_PARTY.md). Das gilt für Code und Dokumentation dieses Repositories; die gebauten und installierten
Programme und eine Hersteller-Firmware behalten ihre eigenen Lizenzen und Bedingungen.

## Danksagung

[coggy9/HKHacking](https://github.com/coggy9/HKHacking) (StockRoot-Abbild und Flash-Verfahren für den Invoke),
[librespot](https://github.com/librespot-org/librespot), [gmrender-resurrect](https://github.com/hzeller/gmrender-resurrect),
[Sendspin](https://github.com/Sendspin/sendspin-go), [shairport-sync](https://github.com/mikebrady/shairport-sync),
[Snapcast](https://github.com/badaix/snapcast), [BlueZ](https://www.bluez.org/), [bluez-alsa](https://github.com/arkq/bluez-alsa),
[dropbear](https://matt.ucc.asn.au/dropbear/dropbear.html), [TonyTromp/tidal-connect-docker](https://github.com/TonyTromp/tidal-connect-docker).
