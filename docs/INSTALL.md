# Installation guide

Afterparty runs on any small computer with a speaker: a Raspberry Pi with a sound HAT or a USB DAC, a mini PC on the
hi-fi amplifier, an old laptop. This guide installs it on **any Linux with systemd and ALSA** (target `generic`).
[Deutsch](INSTALL.de.md)

For the **Harman Kardon Invoke** there is a separate guide, because it needs a hardware step first:
**[INVOKE.md](INVOKE.md)**.

## What you need

- **The device:** Linux with systemd and ALSA (Raspberry Pi OS, Debian, Ubuntu, Fedora, Arch, …) on `amd64`, `arm64` or
  `armv7`, with a speaker or amplifier on a sound card (3.5 mm, HDMI, USB DAC, I²S HAT). Network, preferably wired or good
  Wi-Fi.
- **To build the package:** `git`, `curl`, `python3`, Go ≥ 1.26 and a C compiler for the device (`cc` on the device itself, or a cross compiler:
  `aarch64-linux-gnu-gcc` for `arm64`, `arm-linux-gnueabihf-gcc` for `armv7`). There are no ready-made release packages yet.
- **Receivers** come from your distribution (see step 3); Afterparty brings its own web interface, Cast receiver and
  Bluetooth agent.

## 1. Build the package

On your computer or directly on the device (the repository is private for now: cloning needs access to it):

```sh
git clone https://github.com/framefilter/afterparty.git && cd afterparty
tools/build-generic.sh arm64                         # amd64, arm64 or armv7; without an argument: this computer's architecture
tools/build-wake-models.sh                           # wake word models (fetched from ESPHome's model collection)
tools/make-release.sh --target generic --arch arm64  # -> dist/afterparty-<version>-generic-arm64.tar.gz
```

## 2. Install

Copy the package to the device and run `setup.sh` from it:

```sh
mkdir ap && tar -xzf afterparty-*-generic-arm64.tar.gz -C ap
sudo sh ap/setup.sh --name Kitchen --password 'your web password'
```

`setup.sh` installs to `/opt/afterparty` (`--dir` changes it), writes the settings file `config` (web interface on port
8080, `--port` changes it; time zone from the system) and enables `afterparty.service`. Without `--password` it creates a
password and stores it in `/opt/afterparty/initial-password` (readable by root only) until you set your own.

## 3. Receivers

Afterparty starts every receiver whose program is installed; the others show up as "not installed". On Debian and
Raspberry Pi OS:

```sh
sudo apt install alsa-utils librespot shairport-sync gmediarender snapclient
```

| Receiver | Program | Notes |
|---|---|---|
| Spotify Connect | `librespot` | needs Spotify Premium |
| AirPlay 1 | `shairport-sync` | |
| UPnP / DLNA | `gmediarender` (gmrender-resurrect) | |
| Snapcast | `snapclient` | off by default; set `SNAPCAST_SERVER` |
| Sendspin (Music Assistant) | `sendspin-player` from [sendspin-go](https://github.com/Sendspin/sendspin-go/releases), or `sendspin-cli` (sendspin-cpp) | put it into `/opt/afterparty/bin/`; `sendspin-cli` is used only when `SENDSPIN_SERVER` is set |
| Cast (for Music Assistant, Home Assistant, VLC) | `castrecv`, part of the package | off by default (no login: anyone on the LAN can control it); System > Services |
| Bluetooth A2DP | the system's `bluetoothd` and bluez-alsa (`sudo apt install bluez bluez-alsa-utils`) | switch on in System > Services; Afterparty adds its agent |

### Tidal Connect (optional module, ARM only)

Tidal Connect uses the proprietary `tidal_connect_application` of iFi audio with iFi's device certificate (from
[TonyTromp/tidal-connect-docker](https://github.com/TonyTromp/tidal-connect-docker)). It is **not licensed for your
device**, and Tidal may block it any time. That is why it is never part of a package: you build it yourself as a module
and add it only if you want it. The program exists for 32-bit ARM only, so it runs on a Raspberry Pi and similar boards
(also on 64-bit systems via multiarch), not on x86.

```sh
tools/build-tidal-bundle.sh generic && tools/make-tidal-module.sh      # -> dist/afterparty-tidal-<version>-armhf.tar.gz
# on the device:
sudo sh /opt/afterparty/setup.sh --module afterparty-tidal-*-armhf.tar.gz
sudo sh /opt/afterparty/setup.sh --remove-module tidal                # remove it again
```

The module (about 3.4 MB packed) brings only what current systems lack; the rest comes from the system. If something is
missing, `setup.sh` prints the `apt install` line (on 64-bit with `:armhf`): `libstdc++6 libasound2 libportaudio2
libavahi-client3 zlib1g libogg0`, plus `alsa-utils` and `avahi-daemon`. The speaker then appears in the Tidal app under
its name; Tidal plays into Afterparty's sound chain like every other source.

The program is from 2019 and expects old interfaces. To keep it as safe as possible, the module replaces what it can:
HTTPS goes through a current curl with mbedTLS, its own TLS uses OpenSSL 1.0.2u from Debian's security updates (SSLv3
stays off), FFmpeg 3.4.13 is built without network and TLS. The program itself cannot be updated; it listens on port
2019/tcp in your network.

## 4. First start

Open `http://<device>:8080/` and sign in. A fresh installation starts with a short **setup card** on the home page: your
own web password, how Home Assistant connects (ESPHome, the Afterparty integration or none), and the name and room.
Time zone, holidays, weather and stations are under *Listen*. After that the
device appears under its name in Spotify, AirPlay, UPnP apps and Music Assistant.

## Settings

Most things can be set in the web interface. The file `/opt/afterparty/config` holds what is needed before the web
interface runs:

| Setting | Meaning |
|---|---|
| `ALSA_CARD` | sound card for output and volume (number or name from `aplay -l`) |
| `ALSA_OUTPUT` | set to `"pipewire"` or `"pulse"` when a sound server holds the card (desktop systems) |
| `WEB_PORT`, `WEB_TLS` | port of the web interface; HTTPS: `on` (own certificate) or `acme` (Let's Encrypt, `ACME_*`, see `config.example`; also System > Access & logs) |
| `WIFI_IFACE` | network interface (empty = the one of the default route) |
| `SERVICE_<NAME>` | which receivers run (also in System > Services) |
| `SNAPCAST_SERVER`, `SENDSPIN_SERVER` | servers when they are not found automatically |
| `FIREWALL` | `on` builds an iptables chain for the switched-on services (off by default) |
| `UPDATE_PUBKEY` | release signing key for updates from the web interface |

After changing the file: `sudo systemctl restart afterparty`.

Everything the web interface offers is listed in the [README](../README.md); the HTTP API is in [API.md](API.md), the Home
Assistant integration in [HOMEASSISTANT.md](HOMEASSISTANT.md).

## Update and uninstall

- **Update:** build a newer package and run its `setup.sh` again; settings, keys and pairings stay. With a release signing
  key (`UPDATE_PUBKEY`) System > Backup & update can install signed packages and rolls a failing update back by itself.
- **Uninstall:** `sudo sh /opt/afterparty/setup.sh --uninstall` (settings stay), `--purge` deletes them too.

## Troubleshooting

| Symptom | Check |
|---|---|
| Web interface does not open | `systemctl status afterparty`; is the port (`WEB_PORT`) taken or blocked by a firewall? |
| A receiver says "not installed" | its program is missing (table in step 3); install it, it starts within 30 s |
| No sound | `aplay -l` shows the card; `ALSA_CARD` set to it? A sound server holds the card: `ALSA_OUTPUT="pipewire"` |
| Logs | `/opt/afterparty/log/` and `/opt/afterparty/hook.log`, or System > Services (Log), or `journalctl -u afterparty` |
| Not found in apps | mDNS between Wi-Fi and LAN (see [INVOKE.md](INVOKE.md#discovery-across-wi-fi--lan), same for every device) |

## Another device with its own hardware

Buttons, a light ring or vendor software are **extensions** of a target. How to add a device (driver in afterpartyd,
hook, audio and package): [TARGETS.md](TARGETS.md).
