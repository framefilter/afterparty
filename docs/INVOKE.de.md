# Afterparty auf dem Harman Kardon Invoke

Der **Harman Kardon Invoke** (der Cortana-Lautsprecher, den Harman aufgegeben hat) ist das Gerät, das dieser Fork von
Afterparty unterstützt. Diese Anleitung enthält alles, was nur den Invoke betrifft: den Zugang zur Hardware, den Installer
und was auf diesem Lautsprecher anders ist. Afterparty selbst (Empfänger, Weboberfläche, Wecker, Home Assistant)
beschreibt die [README](../README.md) (englisch). [English](INVOKE.md)

## Was Afterparty auf dem Invoke macht

Nach der Installation erscheint der Lautsprecher als **„HK Invoke“** (in der Weboberfläche änderbar) und spielt alles über
den eigenen DSP und Verstärker. Zusätzlich zu dem, was Afterparty auf jedem Gerät kann, nutzt das Zielgerät Invoke die Hardware des
Lautsprechers:

- das **Drehrad** regelt alle Quellen und bleibt über Bluetooth in beide Richtungen mit der Handy-Lautstärke synchron;
- der **Bluetooth-Knopf** öffnet ein Kopplungsfenster für 5 Minuten (der Leuchtring reagiert); sonst ist der Lautsprecher
  unsichtbar, und er koppelt ohne Abfrage;
- der **Mikrofon-Knopf** und die anderen Tasten lassen sich mit Aktionen belegen (Lautsprecher > Tasten);
- der **Leuchtring** dient als Musik-Visualizer, Lampe, Lichtwecker und Timer-Anzeige und erscheint in Home Assistant als
  Licht;
- die eigenen **Start-, Fehler- und Kopplungstöne** des Lautsprechers lassen sich in der Weboberfläche ersetzen;
- seine **Mikrofone** speisen den optionalen Sprach-Satelliten für Home Assistant (`afterparty_mic`).

Außerdem wird der Lautsprecher abgesichert: SSH nur mit Schlüssel (eigenes dropbear), die offene Root-Shell auf Port 5555
(adb) ist zu, eine Firewall lässt nur die nötigen Ports herein, und die Harman-Clouddienste (Cortana, OTA-Updates,
Absturzberichte, das tote Harman-Spotify) sowie der Bluetooth-Stack des Herstellers (ersetzt durch BlueZ) sind
abgeschaltet, ebenso eine Schleife des Herstellers, die einmal pro Sekunde einen Service-Port der Fertigung abfragt
(`SERVICEPORT="on"` in der config lässt sie an). **Kein Ziel:** Cortana wiederherzustellen.

**Funktionsweise (kurz).** Der Invoke läuft mit Linux 3.8 (Yocto + Android-Teile) auf einem Marvell BG2CD. Die
beschreibbare Partition `/data` übersteht Neustarts, deshalb wird nach dem ersten Flashen nichts mehr am
schreibgeschützten Systemabbild geändert:

1. Ein **gerootetes Stock-Abbild** („StockRoot“ aus [coggy9/HKHacking](https://github.com/coggy9/HKHacking)) liefert den
   ersten Zugang. Es wird mit dem Hersteller-Werkzeug über den Service-USB-Port geflasht, **ohne die gerätespezifische
   Partition `factory_setting` zu löschen** (Teile 1-3 unten).
2. `dnsmasq` (läuft beim Start als root) dient über ein paar Zeilen in `/data/dnsmasq.conf` als **Autostart-Haken** und
   startet `/data/afterparty/hook.sh`, den Überwacher: SSH und Firewall einrichten, Harman-Dienste kürzen, die Dienste am
   Laufen halten.
3. Alle Programme werden mit Docker und Go für das Gerät gebaut (glibc 2.23 / musl, ARMv7; `build.sh`).

Einzelheiten: [ARCHITECTURE.md](ARCHITECTURE.md) (englisch); Forschungsnotizen: [RESEARCH-NOTES.md](RESEARCH-NOTES.md).

## Risiken

- **Du kannst den Lautsprecher unbrauchbar machen.** Flashen des NAND über USB geschieht auf eigene Gefahr. Mach zuerst
  die Sicherung aus Teil 1 und bewahre sie an zwei Orten auf: Die Partition `factory_setting` (Zertifikate, MAC,
  Kalibrierung) gibt es nur im Lautsprecher und in dieser Sicherung. Niemals `l2nand 83` ohne `-m`.
- Dieses Projekt **enthält keine Harman- oder Marvell-Firmware**; `scripts/fetch.sh` lädt sie aus den öffentlichen
  Releases von coggy9/HKHacking. Die NAND-Sicherung nicht weitergeben (enthält die Geräteschlüssel).
- **Tidal Connect** nutzt das proprietäre
  `tidal_connect_application` von iFi audio mit iFis Gerätezertifikat (aus
  [TonyTromp/tidal-connect-docker](https://github.com/TonyTromp/tidal-connect-docker)). Das ist für diesen Lautsprecher nicht lizenziert, Tidal kann es jederzeit sperren. Es ist freiwillig: `./build.sh --no-tidal` und
  `./install.sh --no-tidal` lassen es weg, Release-Pakete enthalten es nie.

### Alte Systemsoftware des Geräts (wichtig)

Afterparty bringt seine eigene Software aktuell mit, **das Betriebssystem des Invoke lässt sich aber nicht
erneuern**. Harmans Stand von 2018 bleibt und enthält Programme, die seit Jahren keine Sicherheitsfixes mehr
bekommen und trotzdem am WLAN hängen:

| Teil | Stand auf dem Gerät | bekannt verwundbar |
|---|---|---|
| Kernel | 3.8.13 (2013) | zahlreiche, nicht nachrüstbar |
| glibc | 2.23 | – (Grundlage für alles andere) |
| wpa_supplicant | 2.5 (2015) | u. a. KRACK (CVE-2017-13077 ff.) |
| dnsmasq | 2.75 (2015) | u. a. CVE-2017-14491 ff., DNSpooq |
| OpenSSL (System) | 1.0.2h (2016) | EOL seit 2019 |
| GnuTLS / libcurl / libxml2 | 3.4.9 / 7.47.1 / 2.9.4 | alle EOL |
| GStreamer | 1.8.3 | EOL |
| BusyBox / dhcpcd | 1.24.1 / 5.5.6 | EOL |

Afterparty nutzt diese Teile so wenig wie möglich und bringt für alles Eigene aktuelle Bibliotheken mit
(eigene curl mit mbedTLS, eigenes mbedTLS für AirPlay, eigenes OpenSSL 3.5 für Snapcast, aktueller
CA-Bestand). Was bleibt, mildert die Einrichtung ab: Die Firewall endet auf `DROP` und lässt nur die
nötigen Ports herein, adbd ist aus, IPv6 ist aus, SSH nimmt nur Schlüssel, und die Update-Server des
Herstellers sind über `/etc/hosts` gesperrt.

**Daraus folgt für den Betrieb:** Stell den Lautsprecher nur in ein Netz, dem du traust. Gib ihn nicht aus
dem Internet frei (keine Portweiterleitung, kein DMZ), und hänge ihn möglichst in ein Gäste- oder IoT-Netz.

**Weitere Härtung je Lautsprecher** (alles aus, bis es in der config steht; siehe `config.example`):
`HARDEN_SYSCTL="on"` (keine ICMP-Umleitungen, verborgene Kernel-Adressen, die sysctl-Abhilfen für CVE-2016-5696 und
CVE-2019-11477), `FIREWALL_FROM` (Ports nur von bestimmten Adressen; Neues gilt 5 Minuten auf Probe und wird
zurückgenommen, wenn es niemand über eine neue SSH-Sitzung mit `sh /data/afterparty/hook.sh --confirm-firewall`
bestätigt), `DNSMASQ_USER="shell"` (DNS-Weiterleitung des Herstellers ohne root, ab dem nächsten Neustart),
`CAST_PLAYER_UID` (GStreamer des Cast-Players ohne root), `MEDIA_UID` (GStreamer für Radio, Podcasts, Weck-Streams,
Ansagen und hochgeladene Klänge ohne root), `SENDSPIN_UID` (sendspin-cli ohne root; die Schlüssel ziehen einmal nach
`/data/afterparty-sendspin` um) und `SERVICE_BLUETOOTH="off"`, das auch den Bluetooth-Funk
sperrt. Der sshd des Herstellers (dropbear 2016.72, im Werksabbild mit `-B`: root ohne Passwort) wird angehalten,
sobald das WLAN steht, und kann nicht mehr starten.

## Installation

> **Aufgebaut auf dem Jailbreak von HKHacking.** Die Teile 1 bis 3 sind die Arbeit von
> [coggy9/HKHacking](https://github.com/coggy9/HKHacking): Sein gerootetes Firmware-Abbild „StockRoot“ und sein Weg
> zum Flashen öffnen den Invoke, und Afterparty setzt dort an, wo sie aufhören. Harmans Werkzeuge zum Neu-Flashen kamen
> über das [HarmanFlash-Release](https://github.com/coggy9/HKHacking/releases/tag/HarmanFlash) von HKHacking in die
> Gemeinschaft, zuerst geteilt vom Reddit-Nutzer theace69 und später auf Harmans Support-Website veröffentlicht.

Der vollständige Weg vom Werkszustand eines Invoke bis zu einem laufenden Afterparty. Die Hardware-Teile (1-3) wurden
einmal an einem Gerät durchgeführt; der Software-Teil (4) ist mit `build.sh` und `install.sh` automatisiert.

> **Teststand.** Der Update-Weg von `install.sh` (SSH, Übertragung per Prüfsummenvergleich, Neustart,
> `verify-install.sh`) wurde gegen das fertige Gerät ausgeführt und hat den Zustand exakt reproduziert. Der Weg der
> **Erstinstallation über adb** (Teil 4, „frisches StockRoot-Gerät“) ist umgesetzt und durchgesehen, wurde aber **noch nicht
> an einem fabrikfrischen Gerät ausgeführt**; das gilt auch für `wifi-setup.sh` und `uninstall.sh` (die Formularfelder der
> WLAN-Einrichtung stammen aus der Hersteller-Bibliothek). Probleme bitte als [Issue](https://github.com/framefilter/afterparty/issues) melden. **Alles einmal lesen, bevor
> es losgeht.**

> ⚠️ Teile 1-3 schreiben in den NAND-Flash des Lautsprechers. Ein Fehler kann ihn unbrauchbar machen. Teil 1
> (Sicherung) ist Pflicht. Den U-Boot-Befehl `l2nand 83` **niemals ohne `-m`** ausführen: Er löscht den ganzen Flash
> inklusive `factory_setting` (Zertifikate, MAC, Kalibrierung des Geräts), die in keinem Firmware-Abbild steht.

## 0. Vorbereitung (PC)

Linux-PC. Nötig: `adb`, `docker`, `go` (≥ 1.26), `curl`, `git`, `file`, `unzip`, `python3`, `socat`, `telnet`, `gh`
(GitHub-CLI, nur für `scripts/fetch.sh`; alternativ die drei Dateien von Hand laden, siehe unten). `docker` muss für
deinen Benutzer ohne `sudo` gehen (prüfen mit `docker ps`).

```sh
git clone https://github.com/framefilter/afterparty.git && cd afterparty   # vorerst privat: braucht Zugang
./scripts/fetch.sh                      # lädt Hersteller-Flashwerkzeug, das geroottete Abbild „StockRoot“ und das OTA aus den
                                        # Releases von github.com/coggy9/HKHacking nach firmware/ (nicht im Git)
sudo cp tools/99-invoke-marvell.rules /etc/udev/rules.d/ && sudo udevadm control --reload && sudo udevadm trigger
```

Ohne `gh`: `Harman.Kardon.INVOKE.Flashing.zip` (Release *HarmanFlash*), `83_IMAGE` (Release *StockRoot*) und
`Harman.Kardon.INVOKE.Driver.OTA2.zip` (Release *FinalOTA*) nach `firmware/` legen, dann
`unzip firmware/Harman.Kardon.INVOKE.Flashing.zip -d firmware/extracted/flashing`. Das StockRoot-Abbild muss die
SHA-256 `f59d0a56f5d3d4cc90b146e2433ec32da36239e6c4373813d57fe92e19326cc7` haben.

### Flashing-Modus (für Teil 1 und 2)

So startet der USB-Modus des Marvell-Boot-ROMs (USB-ID `1286:8174`). Zuerst das Skript aus Teil 1 oder 2 starten und
laufen lassen; in einem zweiten Terminal zeigt `sudo dmesg -w | grep idVendor=1286`, was der PC sieht. Dann:

1. Strom abziehen, den **Service-USB-Port** mit dem PC verbinden.
2. Das **Reset-Loch** (Büroklammer) gedrückt halten, Strom anstecken, weiter halten.
3. Gleich nach dem Anstecken **genau 4× die Mic-aus-Taste** drücken, in ruhigem Takt. Die Anleitung des Herstellers sagt
   „innerhalb von 5 Sekunden“; der genaue Zeitpunkt ist nicht bekannt, also bei Misserfolg einfach noch einmal.
4. Auf die erste neue Zeile am PC achten. **`bcdDevice= 0.02`: Flashing-Modus.** **`bcdDevice= 0.01`: ein normaler Start**,
   zurück zu Schritt 1. (Nach einem `0.02` ist ein späteres `0.01` die normale nächste Stufe.)
5. Reset loslassen, sobald Konsole/U-Boot in der Skriptausgabe erscheint.

Nicht nach dem Leuchtring gehen: Bei gelungenen Anläufen wurde er nicht gelb. Auch ein Lautsprecher, der sich verbindet und
nach etwa 5 Sekunden wieder verschwindet, ist normal gestartet: Das Boot-ROM meldet sich bei jedem Einschalten kurz. Es
kann mehrere Anläufe brauchen. Läuft das Skript mit `sudo`, dann auch `tools/uboot-send.sh` mit `sudo` starten. Die
Anleitung des Herstellers sagt außerdem: Zeigt die Konsole länger als 10 Sekunden „device disconnected“, Strom abziehen,
10 Sekunden warten und wieder anstecken, ohne das USB-Kabel anzufassen (hier nicht ausprobiert).

## 1. NAND sichern (Pflicht)

```sh
tools/usb-ramboot.sh backup         # starten, dann den Flashing-Modus auslösen; bootet Kernel + Ramdisk nur im RAM,
                                    # alle Partitionen read-only, nichts eingehängt, NAND unberührt
scripts/nand-backup.sh              # (zweites Terminal) liest jede Partition zweimal per adb, vergleicht Prüfsummen,
                                    # danach den ganzen Chip roh inkl. OOB -> backup/<zeit>/
python3 scripts/verify-backup.py backup/<zeit>
```

`backup/<zeit>/` **sicher und an zwei Orten** aufbewahren. Es enthält die Geräteschlüssel (`factory_setting`) und
eventuelle WLAN-Zugangsdaten in `app`; nie veröffentlichen. Eine beschädigte `factory_setting` lässt sich nur aus
dieser Sicherung wiederherstellen.

## 2. Gerootetes Abbild flashen

```sh
tools/usb-flash.sh                  # starten; dann Flashing-Modus auslösen. Lädt U-Boot in den RAM, Konsole in recon/
tools/uboot-send.sh "l2nand -m 83"  # flasht firmware/83_IMAGE (StockRoot 11.1842). -m = nur die beschriebenen Blöcke
                                    # löschen. (uboot-send.sh verweigert l2nand ohne -m)
```

Im Log auf `Congratulations! u2nand succeed!` warten. Empfohlene Prüfung, dass `factory_setting`, die B-Partitionen
und die Bad-Block-Tabelle noch mit der Sicherung übereinstimmen:

```sh
tools/uboot-send.sh ramdisk         # bootet wieder die read-only-Ramdisk, ohne Neustart dazwischen
scripts/verify-after-flash.sh backup/<zeit>
```

Lautsprecher aus- und einstecken. StockRoot ist die Hersteller-Version 11.1842 plus Root-Login, adbd an (Port 5555,
ohne Anmeldung) und gesperrte OTA-Server in `/etc/hosts`.

## 3. Lautsprecher ins WLAN bringen

Nach dem Flashen öffnet der Lautsprecher einen unverschlüsselten Zugangspunkt `HK Invoke_XXXXXX` (Adresse
192.168.43.1). PC damit verbinden, dann:

```sh
scripts/wifi-setup.sh "<deine SSID>" "<deine WLAN-Passphrase>"    # WPA2-PSK, 2,4 oder 5 GHz
```

Die Antwort `continue` heißt: Er verbindet sich mit deinem Netz. Meldet das Skript, dass das
Einrichtungsnetz den Kanal gewechselt hat: wieder mit `HK Invoke_XXXXXX` verbinden und denselben Befehl noch einmal
starten. Danach den PC wieder ins Heimnetz; die IP des Lautsprechers im
Router nachsehen. Prüfen: `adb connect <ip>:5555 && adb shell id` muss `uid=0(root)` ausgeben.

> Der Lautsprecher reagiert empfindlich auf die WLAN-Qualität. Am Rand der Reichweite zeigen Pings Verlust und hohe
> Laufzeiten; näher stellen oder an einen guten Access Point binden (`wpa_cli` / Router). Alles Folgende läuft über das
> WLAN; eine schlechte Verbindung macht `install.sh` langsam, aber es setzt fort (nur geänderte Dateien werden übertragen).

## 4. Installieren (baut die Software bei Bedarf)

```sh
./install.sh
```

Der Installer ist **interaktiv**: Er erklärt jeden Schritt und fragt, was er braucht. Er
1. prüft deinen Rechner (`ssh`, `tar`, `adb`),
2. fragt nach der IP-Adresse des Lautsprechers (steht im Router) und prüft, dass sie antwortet,
3. lässt dich einen SSH-Schlüssel wählen (oder erzeugen); der **öffentliche** Schlüssel kommt auf den Lautsprecher, der
   private bleibt bei dir,
4. stellt fest, ob es eine Erstinstallation (über adb) oder ein Update (über SSH) ist; bei der ersten fragt er, ob du den
   Lautsprecher **mit Home Assistant** nutzt (die eigene Weboberfläche bleibt aus, ein Schalter in Home Assistant schaltet
   sie ein) oder **für sich** (Weboberfläche an, kein Angebot an Home Assistant, Music Assistant aus, bis du es einschaltest),
5. fragt die Einstellungen ab: Name des Lautsprechers, Adresse deines Music Assistant für Sendspin (nicht für sich), DHCP-Hostname,
   Bluetooth-Kopplung, Zeitzone, AirPlay an oder aus,
6. fragt, ob **Tidal Connect** installiert werden soll (Standard: nein, weil für diesen Lautsprecher nicht lizenziert),
7. baut die Programme, falls sie fehlen (`./build.sh`: Docker + Go, beim ersten Mal 20-60 Minuten, Ergebnis in `build/`;
   dazu die beiden LADSPA-Plugins der Tonkette: Visualizer-Abgriff und Klang), oder lädt mit `--prebuilt` stattdessen das
   Release-Paket,
8. zeigt eine Zusammenfassung und fragt, bevor etwas geändert wird,
9. bei einem **frischen StockRoot-Gerät**: verbindet sich per adb (Port 5555), prüft Root, Firmware und freien Platz,
   richtet das eigene dropbear mit gerätespezifischem Host-Schlüssel und deinem Schlüssel ein, hängt den Autostart-Haken
   an `/data/dnsmasq.conf` (Original als `dnsmasq.conf.orig` gesichert), startet den Lautsprecher einmal neu, wartet
   auf SSH (und prüft dabei den selbst erzeugten Host-Schlüssel) und schließt dann adb. Über adb gestartete Programme
   enden bei dieser Firmware mit der adb-Sitzung, daher bringt erst der Neustart SSH,
10. kopiert alle Dateien per SSH (nur geänderte), bietet einen Neustart an und führt zuletzt
    `scripts/verify-install.sh` aus; nach einer Erstinstallation ohne Probleme schaltet er SSH aus (außer die eigene config sagt `SSH="on"`). Gibt der Router dem Lautsprecher bei einem Neustart eine neue Adresse, findet der
    Installer ihn am Host-Schlüssel wieder und nennt sie. Ein selbst erzeugtes Web-Passwort zeigt er vor dem letzten
    Neustart.

Die Meldungen sind je nach `$LANG` englisch oder deutsch (erzwingen mit `AFTERPARTY_LANG=en|de`). Optionen überspringen
Fragen: `--ip`, `--key`, `--ha`/`--solo`, `--config`, `--tidal`/`--no-tidal`, `--no-reboot`, `--dry-run`. **Nicht interaktiv** (Skripte):
`./install.sh --non-interactive --ha --ip <ip> --key <pub> [--config DATEI] [--no-tidal]` (`--solo` statt `--ha` für einen
Lautsprecher für sich; eine Erstinstallation braucht eines davon). Späteres erneutes Ausführen
aktualisiert den Lautsprecher; nur geänderte Dateien werden übertragen, und deine Einstellungen auf dem Lautsprecher
bleiben, außer du wählst neue; auch diese Wahl, `--ha` oder `--solo` bei einem Update ändert sie. Separat bauen: `./build.sh [--no-tidal] [--force]`.

**Mehrere Lautsprecher, gleiche Einstellungen:** `--web-password-file DATEI` liest das Web-Passwort aus einer Datei;
`--esphome-key DATEI` legt einen vorgegebenen ESPHome-Verschlüsselungsschlüssel auf den Lautsprecher (Base64 von 32 Byte,
eine Datei je Lautsprecher; sonst erzeugt der Lautsprecher seinen eigenen); `--settings DATEI` übernimmt am Ende
Einstellungen der Weboberfläche über die API des Lautsprechers (`scripts/configure.sh`, ein JSON-Objekt mit einem Eintrag
je Bereich, z. B. `haLink`, `voice`, `timezone`; jeder Wert wird wie in der Weboberfläche geprüft; mit `WEB_TLS="on"` über
HTTPS, festgelegt auf das eigene Zertifikat des Lautsprechers, das `install.sh` per SSH holt). Shell-Einstellungen
(Dienste, Zeitzone, Sendspin-Server) kommen aus `--config DATEI`; `--require-name` lehnt eine solche Datei ohne eigenen
Lautsprechernamen ab (nicht leer, nicht der Standard „HK Invoke“). Der DHCP-Hostname darf nur Buchstaben, Ziffern und
Bindestriche enthalten.

**Ohne Bauen:** `./install.sh --prebuilt [TAG]` nimmt das Release-Paket von GitHub (neuestes Release oder der angegebene Tag),
statt zu bauen: kein Docker, wenige Minuten. Es wird gegen seine `.sha256` und seine Signatur geprüft
(`scripts/verify-release.sh`: Schlüssel aus `docs/release-key.pub` oder `--update-key DATEI`); ohne Schlüssel
bricht die Installation ab. Ohne `build/` macht der Installer das von selbst, sobald es ein Release gibt. `--package DATEI` installiert ein Release-Paket aus einer Datei (seine `.sig`
daneben), genauso geprüft. Afterparty hat noch keine Releases veröffentlicht, `--prebuilt` findet also nichts, bis es
welche gibt; bis dahin selbst bauen oder `--package` mit einem signierten Paket nehmen, das man bekommen hat. Tidal
Connect ist nicht enthalten (proprietär, nicht unseres zum Weitergeben); wer es will, baut selbst.

Nach dem Neustart kommen die Dienste binnen etwa 90 s hoch.

## 5. Benutzen

| Quelle | Wie |
|---|---|
| Bluetooth | am Lautsprecher den **Bluetooth-Knopf kurz drücken** (der Leuchtring reagiert; erneutes Drücken schließt das Fenster), dann „HK Invoke“ innerhalb von 5 Minuten am Handy koppeln (ohne PIN). Es bleibt gekoppelt und verbindet sich selbst wieder, auch wenn der Lautsprecher nicht sichtbar ist. Mit `BLUETOOTH_PAIRING="always"` bleibt er dauerhaft sichtbar |
| Spotify | „HK Invoke“ erscheint in der Geräteliste der Spotify-App (gleiches WLAN; Premium) |
| UPnP/DLNA | anfangs aus: unter System > Dienste einschalten, dann „HK Invoke“ in der UPnP-App als Renderer wählen; https://-Streams gehen (aktueller CA-Bestand) |
| Music Assistant | Der Player erscheint über Sendspin (`SENDSPIN_SERVER` setzen) und, wenn der Cast-Anbieter ihn findet, als Chromecast; sonst im Google-Cast-Anbieter unter „known hosts“ per IP eintragen, wenn mDNS nicht zwischen WLAN und LAN durchkommt |
| AirPlay | „HK Invoke“ erscheint im AirPlay-Menü von iPhone, iPad und Mac (AirPlay 1, nur Audio) |
| Weboberfläche | `http://<ip-des-lautsprechers>/` (Port 80): Anmeldeseite, Passwort von `install.sh` gesetzt (oder bei der Erstinstallation ein zufälliges, das am Ende einmal angezeigt wird). Der Lautsprecher speichert nur einen gesalzenen PBKDF2-Hash. Änderbar unter System > Zugang & Protokolle oder später mit `scripts/set-web-password.sh` |
| Tidal | „HK Invoke“ erscheint in der Tidal-Connect-Liste der Tidal-App |
| Snapcast | anfangs aus. System > Dienste > Snapcast an, und `SNAPCAST_SERVER="host"` in `/data/afterparty/config`; der Lautsprecher meldet sich dann als Client bei deinem snapserver an (Multiroom, synchron mit den anderen Räumen). Der Server sollte 48000:16:2 senden (FLAC oder PCM); in snapweb für diesen Client etwa 100 ms Latenz einstellen |

Das Drehrad regelt alle Quellen; der Lautstärkeregler in Spotify, AirPlay, Cast und Bluetooth bewegt dieselbe Lautstärke,
ebenso der in UPnP und Snapcast. In Music Assistant, Cast, Bluetooth, UPnP und Snapcast folgt der Regler auch dem Drehrad, in
Spotify und AirPlay nicht (der Lautsprecher folgt ihnen schrittweise). Snapcast braucht dafür den Steuer-Port des Servers
(1705); ohne ihn ist es wie bei Spotify. Logs liegen unter `/data/afterparty/log/` auf dem Lautsprecher
(`ssh root@<ip> 'tail -f /data/afterparty/log/*.log'`).

### Weboberfläche, Wecker, Home Assistant

- **Wecker/Timer:** zuerst die Zeitzone einstellen (Hören > Wecker & Timer). Ein Wecker kann über N Sekunden auf eine Ziellautstärke
  ansteigen, Signaltöne oder einen Webradio-Sender spielen, schlummern und sich nach einer Grenze selbst stoppen. Timer
  nutzen die Timer-Animation des Leuchtrings. Die Mikrofon-Taste ist standardmäßig auf *smart* gelegt (Wecker schlummern /
  Timer beenden / Stumm); Lautsprecher > Tasten protokolliert Name und Wert jeder gemeldeten Taste, damit du sie belegen kannst.
- **WLAN-Wächter:** Netzwerk > WLAN & Netzwerk. Er liest alle 20 s die Funkstrecke (Signal, gescheiterte Sendungen, verpasste Beacons)
  und prüft per ARP, ob der Router antwortet (Ping dürfen Router ignorieren, ARP nie). Nach drei schlechten Messungen in Folge
  (Standard: 20 % Sendefehler oder Verlust zum Router, 150 ms oder Signal unter -80 dBm) und frühestens 5 Minuten nach dem
  letzten Wechsel sucht er und wechselt nur zu einem klar besseren Access Point deines Netzes; sonst bleibt er. Ignoriert der
  Router die Prüfung bei einwandfreier Funkstrecke, pausiert er die Prüfung, statt zu wechseln. Bei schwachem Signal sucht er
  ab und zu; dabei wechselt wpa_supplicant oft selbst. „Access Points suchen“ listet sie auf und erlaubt den Wechsel von
  Hand; *Probelauf* protokolliert nur.
- **Home Assistant:** Bereich Home Assistant: Home Assistant bindet den Lautsprecher als ESPHome-Gerät an (Mediaplayer,
  Sprache, Webradio, Kopplung, Timer, Wecker-Tasten, Sensoren, Tasten-Ereignisse), siehe „Connect to Home Assistant“ im
  README.
- **Leuchtring:** kann als Visualizer der Musik aller Empfänger folgen (Lautsprecher > Leuchtring: Spektrum, Pegel oder
  Puls, Farbe, Helligkeit, Start-LED; anfangs aus) oder als Lampe in jeder Farbe leuchten. Ein laufender Timer zeigt seine
  Restzeit als Füllstand. Drehrad, Stumm, Wecker, Timer und Tasten zeigen weiter ihre eigenen Animationen. In Home Assistant
  ist der Ring ein Licht mit Farbe, Helligkeit und Effekten.
- **Wecker, mehr:** *Lichtwecker* (der Ring wird N Minuten vor der Weckzeit von tiefrot bis warmweiß heller), *nächstes
  Mal aussetzen* (einmalig), *beim Stoppen ausblenden*, und jede Stream- oder Datei-Adresse als Ton (z. B. eine Datei auf
  dem Musikserver).
- **Schlummertimer:** Start, 15-90 Minuten: die Musik wird über 30 s leiser und alle Quellen halten an.
- **Läuft gerade:** Titel und Interpret von Spotify, AirPlay, Bluetooth, Cast, Webradio und Sendspin (Music Assistant); UPnP, Tidal und
  Snapcast erscheinen als spielend, solange sie den Lautsprecher nutzen. Bluetooth lässt sich in der Weboberfläche anhalten
  und weiterschalten.
- **Quellen und Lautstärke** (Lautsprecher > Klang): Beginnt eine zweite Quelle, spielt die neueste, die anderen pausieren
  (Bluetooth und Cast halten wirklich an, das Webradio stoppt, die übrigen sind stumm, bis sie wieder beginnen, und kommen
  5 s nach dem Ende der neuesten zurück). *Alle spielen zusammen* stellt das alte Verhalten her. Höchste Lautstärke gesamt und
  je Quelle, Startlautstärke je Quelle (z. B. Bluetooth beginnt immer mit 25 %).
- **Klang** (Lautsprecher > Klang): Bass und Höhen (±12 dB), *Loudness* (mehr Bass und Höhen, je leiser er spielt) und
  *Nachtmodus* (gleicht laute und leise Stellen an). Gilt für alle Quellen, wirkt sofort.
- **Durchsagen:** Home Assistant spielt Sprachausgabe oder eine Audio-Adresse als Ansage auf dem Mediaplayer des
  Lautsprechers; *Chime*, *Door bell* und *Beep* sind Knöpfe. Die Musik wird solange leiser (Lautsprecher > Klang, *Quellen und Lautstärke*: um wie viel dB).
  Hören > Radio hat Probe-Knöpfe, eine Taste lässt sich auf den Gong legen.
- **Dienste** (System > Dienste): Spotify, UPnP, Cast, AirPlay, Sendspin, Bluetooth, Tidal und Snapcast ein- oder ausschalten.
  Ein ausgeschalteter Dienst startet nicht, seine Ports bleiben zu. Ein Dienst, der immer wieder abstürzt, wird mit
  wachsenden Pausen (30 s ... 30 Min.) neu gestartet und als fehlerhaft angezeigt.
- **Sichern und wiederherstellen** (System > Sicherung & Update): eine Datei mit Einstellungen, Kopplungen, Spotify-Anmeldung und
  SSH-Schlüsseln (enthält Geheimnisse); zurückgespielt ist alles wieder da, z. B. nach einem Zurücksetzen, außer den
  Zugangsdaten für Let's Encrypt (verschlüsselt mit einem Geräteschlüssel, der auf dem Lautsprecher bleibt; nach einem
  Zurücksetzen oder auf einem anderen Gerät neu eintragen). Das
  *Diagnosepaket* (Status, Einstellungen ohne Geheimnisse, Protokolle) ist für Fehlerberichte.
- **HTTPS:** System > Zugang & Protokolle (oder `WEB_TLS` in `/data/afterparty/config`) schaltet die Weboberfläche auf HTTPS; HTTP leitet
  dann um. Auch der HTTP-Port 80 spricht dann HTTPS (`https://<Lautsprecher>:80/`; einfaches HTTP dort leitet auf genau
  diese Adresse um), so geht die Oberfläche auch durch Netze, die nur Port 80 zum Lautsprecher durchlassen. *Eigenes Zertifikat* (`WEB_TLS="on"`) gilt sofort, der Browser warnt einmal. *Let's Encrypt* (`WEB_TLS="acme"`)
  holt über die DNS-Challenge ein vertrauenswürdiges Zertifikat für einen Namen in der eigenen Domain (Cloudflare, Hetzner
  Console, deSEC, netcup, Gandi, Porkbun, Namecheap oder ACME-DNS): Der Lautsprecher muss dafür nicht aus dem Internet erreichbar sein, der Name muss aber im
  eigenen Netz auf ihn zeigen (Router, Pi-hole, eigener DNS). Bis das Zertifikat da ist, und beim Aufruf über die
  IP-Adresse, gilt das eigene Zertifikat; erneuert wird es etwa 30 Tage vor Ablauf von selbst. Die Zugangsdaten des
  DNS-Anbieters stehen verschlüsselt in der config (AES-256-GCM mit einem Geräteschlüssel `secret.key`, der nicht in die
  Sicherung kommt; nach dem Zurückspielen auf ein anderes Gerät neu eintragen) und erscheinen weder in der Oberfläche noch
  im Diagnosepaket. Gegen jemanden mit Root auf dem Lautsprecher hilft das nicht, deshalb dem Token die kleinsten Rechte
  geben, die der Anbieter erlaubt (nur DNS, nur diese Zone). Mit einer *Challenge-Domain* (`ACME_DNS_ALIAS`) zeigt
  `_acme-challenge.<name>` per CNAME auf einen Namen in einer anderen Zone (z. B. eine kostenlose deSEC-Zone), und der
  Lautsprecher braucht nur ein Token für diese Zone; empfohlen bei netcup, dessen API-Schlüssel alle Zonen des Kontos
  ändern darf.
- **Uhr:** Der Lautsprecher stellt seine Uhr nach dem Start und alle 6 h per NTP (`NTP_SERVER`); die Startseite warnt, wenn
  sie mehr als 2 s falsch geht.

### Erkennung zwischen WLAN ↔ LAN

Viele Router (z. B. FRITZ!Box) leiten Multicast nicht zwischen WLAN und LAN weiter. Ein PC im LAN sieht den
Lautsprecher dann nicht per mDNS, obwohl Handys im WLAN ihn sehen. Auswege: die IP verwenden (Cast „known hosts“,
`SENDSPIN_SERVER`) oder den Client ins WLAN setzen.

## 6. Wartung

- **Aktualisieren:** `git pull && ./build.sh && ./install.sh --ip <ip> --key <pub>` (oder `./install.sh --prebuilt`). Bevor
  neue Dateien an ihren Platz kommen, werden die alten nach `/data/afterparty/.prev` gesichert; fällt danach binnen 10 Minuten
  ein Dienst wiederholt aus, kehrt der Lautsprecher von selbst zur vorigen Version zurück (System > Sicherung & Update zeigt
  das und hat einen Knopf zum Zurücknehmen von Hand). Die vorige Version bleibt auch
  nach den 10 Minuten, bis das nächste Update den Platz braucht. Fünfmal kurz die Reset-Taste in 10 Sekunden geht ebenfalls
  zurück, auch wenn das eigene Programm des Lautsprechers nicht mehr läuft; nach dem Einstecken erst mindestens 3 Minuten warten
  (vorher startet ein Druck Harmans Zurücksetzen, das Afterparty löscht). `install.sh` braucht eingeschaltetes SSH.
- **Update aus der Weboberfläche:** System > Sicherung & Update prüft die Release-Seite und installiert ein neueres Release.
  Dafür braucht es den Signaturschlüssel der Releases in `/data/afterparty/config` (`UPDATE_PUBKEY`, setzt `install.sh` aus
  `--update-key DATEI` oder `docs/release-key.pub`, sobald es eine config installiert, und mit `--update-key` auch bei
  einem einfachen Update): nur damit signierte Pakete werden angenommen. Bietet die Release-Seite eine neuere Version an,
  die mit einem anderen Schlüssel signiert ist (etwa die des Originalprojekts auf einem Lautsprecher mit einem Fork und
  eigenem Schlüssel), sagt System > Sicherung & Update das und bietet nichts zum Installieren an. Per SSH installiert
  `afterpartyd -update-file <paket>` (seine `.sig` daneben) mit denselben Prüfungen. Die Release-Prüfung ist aus, solange die config nicht
  `UPDATE_CHECK="on"` sagt (bis Afterparty einen eigenen Release-Kanal hat): keine Anfragen an die Release-Seite, die
  Seite sagt dann, wie man aktualisiert.
- **Mehrere Lautsprecher:** `scripts/rollout.sh --package <paket> --key <pub> <ip> <ip> ...` aktualisiert sie nacheinander
  per SSH (mit `-update-file`), wartet, bis jeder Lautsprecher das Update bestätigt, und hält beim ersten an, der es
  ablehnt oder zurücknimmt. `--sign-key DATEI` signiert das Paket vorher. Die Signatur deckt Version, Gerätepaket und
  Prüfsumme ab: Der Lautsprecher nimmt nur ein Paket für sein Gerät und nur eine höhere Version (kein Downgrade; zurück
  geht es mit dem Knopf zum Zurücknehmen, der die Anmeldung im Browser braucht). Ohne Internet am Lautsprecher dort Paket
  und `.sig` hochladen.
- **Releases (Betreuer):** einmal einen Schlüssel erzeugen mit `(cd src/relsign && go run . keygen ~/.config/afterparty/release.key)`
  und den ausgegebenen öffentlichen Schlüssel in `docs/release-key.pub` eintragen. Der geheime bleibt offline, nie in CI.
  Bauen und signieren von Hand: `./build.sh --no-tidal && tools/make-release.sh --key <datei>` (braucht einen sauberen
  Tag `v1.2.3`); die Schritte stehen in `RELEASE.md`.
- **Tests ohne Lautsprecher:** `tests/run.sh` (läuft auch in der CI).
- **Prüfen:** `scripts/verify-install.sh --ip <ip> --key <pub>` (prüft auch die Plugins der Tonkette, die Quellen-Regler und den Hersteller-Dienst `audio-ui`).
- **Gerätetest:** `scripts/smoke.sh --ip <ip> --key <pub> [--token lf_…] [--listen]`. Geht tiefer als verify und schreibt
  einen Bericht als Markdown:
  - jedes Quellen-PCM öffnet
  - Regler und die Datei des Klang-Plugins sind da
  - CPU-Last der Tonkette
  - Uhr, NTP und Watchdog
  - jedes Aufnahmegerät wird mit Pegel aufgenommen, um das Mikrofon für den Sprachassistenten zu finden
  - mit Schlüssel: API, Sicherheits-Header und Herkunftsprüfung
  - mit `--listen`: Gong, Radio, Absenken, Überblenden und Briefing, einzeln abgefragt
- **Hardware-Watchdog:** `WATCHDOG="on"` in `/data/afterparty/config` (nur wenn `smoke.sh` ein `/dev/watchdog` gefunden hat und
  es nicht belegt ist). `afterpartyd -watchdog` setzt eine Frist von 60 s und füttert ihn nur, solange der Hook lebt. Nach
  3 Starts ohne 30 Minuten stabile Laufzeit bleibt er aus; wieder scharf schalten: `/data/afterparty/watchdog-unstable`
  löschen. Die Notbremse schließt ihn ordentlich.
- **`mcu-interface` nicht beenden** (Hersteller-Dienst für Ring und Verstärker): Der Hersteller-Überwacher startet dann seinen
  Stapel im Wiederherstellungsmodus neu, `audio-ui` verliert die Verbindung zum Router und der Verstärker bleibt stumm.
  Ein Neustart des Lautsprechers behebt das.
- **Afterparty nicht mit `disable-hook` abschalten.** Nach einem Neustart mit `/data/afterparty/disable-hook` tut der
  Hook nichts, aber der Start hält adb und den SSH-Server des Herstellers trotzdem an: **Der Lautsprecher hat dann
  kein SSH, kein adb und keine Weboberfläche, und übers Netz lässt sich das nicht rückgängig machen.** Zum Abschalten
  `./uninstall.sh` nehmen.
- **Alle Einstellungen löschen:** Zum Neuanfang oder vor dem Weitergeben die **Reset-Taste** (das Loch) bei laufendem
  Lautsprecher etwa 10 Sekunden halten, bis der Leuchtring rot wird und abläuft (jede Taste bricht ab), oder in der
  Weboberfläche **System > Sicherung & Update > Alle Einstellungen löschen** wählen (fragt noch einmal nach dem
  Web-Passwort).

  > **Achtung:** Der Lautsprecher behält seine jetzige Afterparty-Firmware: Nichts wird neu installiert oder
  > zurückgestuft. Alle Einstellungen werden gelöscht, du richtest ihn danach neu ein: WLAN, das Web-Passwort und das
  > erneute Hinzufügen zu Home Assistant.

  Gelöscht werden Kopplung und ESPHome-Schlüssel von Home Assistant, Web-Passwort, Anmeldungen und API-Schlüssel, alle
  Einstellungen, eigene Aktivierungswörter und Klänge, Bluetooth-Kopplungen, Spotify- und andere Anmeldungen,
  Zertifikate, SSH-Schlüssel, Protokolle, der Netzwerkname und das WLAN. Es bleiben die installierte Software samt
  Rücknahme-Kopie und Harmans Gerätedaten (Kalibrierung, MAC-Adresse). Der Lautsprecher startet neu und öffnet sein
  Einrichtungsnetz `HK Invoke_XXXXXX` (falls nicht: die Mikrofon-Taste 5 Sekunden halten). Danach: ins WLAN bringen wie
  in Teil 3, `http://<ip>/` öffnen und ein neues Web-Passwort wählen (danach startet die
  Einrichtung), in Home Assistant
  das alte Gerät löschen und neu hinzufügen (es hat einen neuen Schlüssel). Ließ sich etwas nicht löschen oder blieb
  das WLAN, bleibt der Lautsprecher in seinem Netz und die Weboberfläche zeigt das nach der Anmeldung. Wie es arbeitet:
  [FORK_NOTES.md](../FORK_NOTES.md#erase-all-settings).
- **Deinstallieren:** `./uninstall.sh --ip <ip> --key <pub> [--purge]` (entfernt den Autostart-Haken, stellt
  `dnsmasq.conf` wieder her, startet neu; `--purge` löscht auch `/data/afterparty`).
- **Werkszustand:** Die Hersteller-Firmware lässt sich mit dem Hersteller-Werkzeug erneut flashen (`l2nand -m 83` mit
  dem Hersteller-Abbild); eine beschädigte `factory_setting` aus der Sicherung wiederherstellen.

## 7. Fehlersuche

| Symptom | Prüfen |
|---|---|
| `adb shell id` zeigt nicht root | Kein StockRoot (Firmware 12.x hat adbd aus und Port 22 zu) – Teil 2 |
| `install.sh` langsam oder Zeitüberschreitung | WLAN-Verbindung (Ping-Verlust); Lautsprecher näher stellen, erneut starten – unveränderte Dateien werden übersprungen |
| SSH verweigert | Nach einer Erstinstallation ist es aus: in Home Assistant (*SSH*) oder unter System > Zugang & Protokolle einschalten. Sonst: `--key` muss der öffentliche Schlüssel zum privaten Schlüssel/Agenten sein; zu viele Agent-Schlüssel erschöpfen die 10 Versuche von dropbear → `-o IdentitiesOnly=yes` |
| Kein SSH, obwohl es eingeschaltet ist | adb bleibt nach der Installation endgültig aus, auch wenn das eigene dropbear ausfällt (der Hook versucht es in jedem Durchlauf neu). Die Weboberfläche geht weiter: Ein signiertes Update (System > Sicherung & Update) kann ein kaputtes dropbear ersetzen, System > Zugang & Protokolle verwaltet die SSH-Schlüssel. Sonst bleibt nur der Weg über das Flashen aus Teil 2 (`tools/usb-ramboot.sh backup` liest nur) |
| Dienst fehlt | `ssh root@<ip> 'ps; tail /data/afterparty/log/<dienst>.log'`; der Haken startet tote Dienste alle 30 s neu |
| Bluetooth nicht sichtbar | `scripts/verify-install.sh`; `/data/afterparty/log/bluetooth-*.log`; `hciconfig hci0` muss `UP RUNNING PSCAN ISCAN` zeigen |
| Music Assistant meldet „Legacy-Modus“ bei Sendspin | Nur mit sendspin-go erwartet, das den unverschlüsselten Dialekt spricht: Es läuft, wenn `SENDSPIN_SERVER` leer ist oder `SENDSPIN_CLIENT="go"` gesetzt ist, und wird akzeptiert, solange „Allow legacy clients“ an ist. Mit `SENDSPIN_SERVER="host:8927"` nutzt der Lautsprecher sendspin-cli (aktuelles Protokoll) |
| Kein Ton, „audio-ui nicht erreichbar“ | `scripts/verify-install.sh` (Plugins, `audio-ui`, Quellen-Regler); meist hilft ein Neustart des Lautsprechers. Fehlt `/data/afterparty/lib/ladspa/afterparty-viz-tap.so` oder `afterparty-eq.so`, erneut `install.sh` ausführen (die Tonkette braucht beide) |
| Eine Quelle ist stumm | Start: steht sie auf *pausiert (andere Quelle)*? Sie kommt 5 s nach dem Ende der anderen zurück, oder *Alle spielen zusammen* wählen (Lautsprecher > Klang). `amixer -c 0 sget "Quelle spotify"` sollte 255 sein |
| Ein Dienst fällt wiederholt aus | Die Startseite zeigt es unter *Probleme*; System > Dienste, Protokoll. Nach einem Update geht der Lautsprecher von selbst zurück; sonst den Dienst ausschalten |
| Wecker zur falschen Zeit | Die Startseite warnt, wenn die Uhr falsch geht; `NTP_SERVER` prüfen und ob der Lautsprecher ihn erreicht (`/data/afterparty/hook.log`) |
| Tidal-Anmeldung scheitert | Das iFi-Zertifikat wurde evtl. gesperrt; hier nicht behebbar |
