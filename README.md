<p align="center"><img src="docs/icon.svg" alt="Afterparty" width="96" height="96"></p>

# Afterparty

_Turns a small computer with a speaker into a smart speaker_

## Where this comes from

Afterparty started from [Leuchtfeuer](https://github.com/shrippen/leuchtfeuer) by shrippen. Their reverse-engineering
and firmware work is what made these speakers usable at all, and everything here builds on it. Thank you.

This fork goes in a different direction: a Home Assistant voice satellite first, plus hardening. It isn't a
replacement for the original, and it isn't a criticism of it. If you want the original, use Leuchtfeuer. Where
something here fits the original, it is welcome to flow back upstream, and improvements from Leuchtfeuer are welcome
here too.

Afterparty is based on Leuchtfeuer v1.0.4 and is not affiliated with or endorsed by its author. What this fork does
differently and why: [FORK_NOTES.md](FORK_NOTES.md). Its releases are signed with its own key
([docs/release-key.pub](docs/release-key.pub)), so speakers installed from Afterparty accept only Afterparty's
packages, and Leuchtfeuer speakers keep taking Leuchtfeuer's. Please report problems with Afterparty
[here](https://github.com/framefilter/afterparty/issues), not upstream.

### How to verify

This repository's history starts with the original project's own history, unchanged: its commits up to the tag
`v1.0.4` (commit `77e4cdb`) keep their original IDs and authors. Everything Afterparty changed comes after that tag,
as a series of commits that each do one thing and say why. To check the base and read every change:

```sh
git remote add upstream https://github.com/shrippen/leuchtfeuer
git fetch upstream --tags
git rev-parse v1.0.4^{commit}          # 77e4cdb..., the original's release tag
git merge-base --is-ancestor v1.0.4 main && echo "main is built on v1.0.4"
git log --reverse v1.0.4..main          # every change since, oldest first; add -p for the diffs
git diff v1.0.4 main --stat             # all differences from v1.0.4, file by file
```

The series was put together for review from the fork's working history, so the commits in between were not built
and tested one by one; the end of the series is the tested state. Later changes are plain commits on top.

Afterparty makes a **network and smart speaker** out of any small Linux computer with a speaker: a Raspberry Pi with a
sound HAT, a mini PC on the hi-fi amplifier, or a smart speaker whose vendor gave it up, like the **Harman Kardon Invoke**.
The shared part (receivers, web interface, alarms, Home Assistant) is the same everywhere; what a device has on top
(buttons, a light ring, its own amplifier) comes from its **target**. [Deutsch](docs/README.de.md)

| Target | Device | Guide |
|---|---|---|
| `generic` | any Linux with systemd and ALSA: Raspberry Pi, mini PC, old laptop | [docs/INSTALL.md](docs/INSTALL.md) |
| `invoke` | Harman Kardon Invoke (the abandoned Cortana speaker): volume knob, buttons, light ring, microphones | [docs/INVOKE.md](docs/INVOKE.md) |

Another device with its own hardware: [docs/TARGETS.md](docs/TARGETS.md).

## Receivers

After the install the device shows up under its name in:

| What | How | Notes |
|---|---|---|
| **Spotify Connect** | [librespot](https://github.com/librespot-org/librespot) | needs a Spotify Premium account |
| **UPnP / DLNA renderer** | [gmrender-resurrect](https://github.com/hzeller/gmrender-resurrect) | works with e.g. Symfonium, BubbleUPnP, foobar2000 |
| **Sendspin** (Music Assistant) | [sendspin-cli](https://github.com/Sendspin/sendspin-cpp-cli) (sendspin-cpp) when a server is set and it is installed (the Invoke package has it), otherwise [sendspin-go](https://github.com/Sendspin/sendspin-go) | sendspin-cli speaks the current protocol with encryption; sendspin-go only the "legacy" (unencrypted) dialect |
| **AirPlay** (AirPlay 1) | [shairport-sync](https://github.com/mikebrady/shairport-sync) | iPhone, iPad, Mac; AirPlay 2 is not supported (multiroom: Snapcast or Sendspin) |
| **Google Cast** (audio) | own receiver emulation (`src/castrecv`) | only for senders that do not verify the device with Google: Music Assistant, Home Assistant, VLC, pychromecast. **Not** YouTube / Spotify-Cast / Chrome tab. Off by default: anyone on the LAN can control it without a login |
| **Snapcast** (optional) | [snapclient](https://github.com/badaix/snapcast) | multiroom in sync with other Snapcast speakers; off by default, needs your snapserver |
| **Bluetooth A2DP sink** | BlueZ + bluez-alsa + own agent (`src/btagent`) | pairing window from the web interface, Home Assistant or a button; remembers pairings, phone volume stays in sync |
| **Tidal Connect** (optional, ARM only) | proprietary iFi binary | **not licensed for your device**, can be revoked – opt-in, never in a package: Invoke see [INVOKE.md](docs/INVOKE.md#risks), others as a module, see [INSTALL.md](docs/INSTALL.md) |

The sound can also go to another sound card (HDMI, USB) or a **Bluetooth speaker** (Settings > Output).

## Web interface

Port 80 on the Invoke, 8080 elsewhere; optional HTTPS, light and dark design, English/German,
live updates. On the first start, a **setup card** asks for a password, how Home Assistant connects, and the name and room.

- **Now playing** (title and artist from Spotify, AirPlay, Bluetooth, Cast, web radio) and volume
- **Web radio** with a **station search** (radio-browser.info) and favourites on buttons
- **Alarms** (fade-in, snooze, radio, beeps or any stream address, not on public holidays, skip once, fade out), **timers**
  and a **sleep timer**
- a **morning briefing**: greeting, weather, severe weather warnings, pollen, calendars (ICS, also waste collection), news
  such as *tagesschau in 100 Sekunden*, Home Assistant templates; spoken via Home Assistant TTS; also as an alarm sound
- **Sound** (bass, treble, loudness, night mode, applied at once) and **room correction** measured with your phone
- **Source rules** (the newest source plays, the others fade out and pause), **volume limits** and a **level trim** per source
- **Announcements** over the music (text-to-speech, door bell)
- **Home Assistant**: as an **ESPHome device** (Home Assistant's built-in ESPHome integration: media player, voice
  assistant with the wake word detected on the speaker, timers, updates, light ring, buttons and sensors), or with
  MQTT discovery (volume, mute, web radio, Bluetooth pairing, timers, alarm buttons, announcements, now playing,
  sensors), a [custom integration](docs/HOMEASSISTANT.md) with a real media player, and a **voice satellite** for
  Assist (Wyoming, optional, with a microphone)
- the **Wi-Fi guard** (measures the real link quality and switches to a better access point of the same network)
- **services on/off**, **backup and restore**, a **diagnostics package**, **signed updates with automatic rollback**
- an overview of **other Afterparty speakers** (copy settings, start updates)
- **API keys**, **SSH keys**, **Prometheus metrics**, a **live log**, **syslog** forwarding
- **sounds**: replace Afterparty's tones with your own files

On devices with these extensions also: **button mapping** (any button, learned by pressing it), the **light ring**
(visualizer, lamp, sunrise light, timer progress, a light in Home Assistant) and the device's **own sounds**.

The web interface sends strict security headers and checks the origin of every request. Streams reconnect by themselves;
an alarm whose station fails rings with the built-in tone. An optional **hardware watchdog** restarts a hung device.
API: [docs/API.md](docs/API.md).

**Not a goal:** a cloud voice assistant. The optional voice satellite only passes the microphone to your own Home Assistant.

## How it works (short)

A small supervisor (`hook.sh`, started by systemd or by the device's own boot) starts and watches the receivers, sets up
the firewall and SSH where the target wants it, and keeps time. **afterpartyd** serves the web interface and the API and
runs alarms, timers, the briefing, Home Assistant and the volume. All sources play into **one ALSA chain** with per-source
controls, the sound plugin and the visualizer tap, which ends at the device's output. Details:
[docs/ARCHITECTURE.md](docs/ARCHITECTURE.md).

## Install

This section takes a **Harman Kardon Invoke** from the factory state to a speaker in Home Assistant. For any other Linux
computer, see [Any Linux](#any-linux) at the end of this section. Details for every step are in
[docs/INVOKE.md](docs/INVOKE.md).

> **Not tested yet.** The first install on a factory-fresh Invoke has not been run yet:
> flashing (step 3), `scripts/wifi-setup.sh` and the installer's first run over adb (step 4) are implemented and
> reviewed, but nobody has done them end to end on a new speaker. What has been run on a real speaker is the update
> path of `install.sh` and updates of a running speaker. Flashing can brick the speaker: read
> [docs/INVOKE.md](docs/INVOKE.md) once before you start, and take the backup in step 3.

### What you need

- A Harman Kardon Invoke, a USB cable for its service port, and a paper clip for the reset pinhole.
- A Linux PC with `adb`, `docker`, `go` (1.22 or newer; it fetches the pinned toolchain by itself), `curl`, `git`,
  `unzip`, `python3`, `socat`, `telnet`, `ssh` and `gh` (GitHub CLI, only to download the firmware files).
- A 2.4 GHz Wi-Fi with WPA2, and Home Assistant with its ESPHome integration (built in).
- Access to the repository: it is private for now.

### 1. Get the code

```sh
git clone https://github.com/framefilter/afterparty.git && cd afterparty
```

There are no published release packages yet. Releases are built and signed offline with Afterparty's key
([RELEASE.md](RELEASE.md)) and go onto GitHub only once the repository is public, so `./install.sh --prebuilt` finds
nothing for now. Build the programs yourself (step 2). A signed package you were given works too:
`./install.sh --package FILE`, with its `.sig` next to it.

### 2. Build

```sh
./build.sh --no-tidal       # every program for the Invoke into build/; Docker and Go, 20-60 minutes the first time
```

`--no-tidal` leaves out Tidal Connect, which is not licensed for this speaker (see [Risks](docs/INVOKE.md#risks)).
If you skip this step, `install.sh` offers to build.

### 3. Back up and flash the speaker (once)

Flashing mode, the backup and the flash are described step by step in [docs/INVOKE.md](docs/INVOKE.md), parts 0 to 3.
The commands, in order:

```sh
./scripts/fetch.sh          # vendor flashing tool and the rooted image "StockRoot" (coggy9/HKHacking) into firmware/
sudo cp tools/99-invoke-marvell.rules /etc/udev/rules.d/ && sudo udevadm control --reload && sudo udevadm trigger
tools/usb-ramboot.sh backup         # then put the speaker into flashing mode; boots from RAM, the flash stays untouched
scripts/nand-backup.sh              # in a second terminal: every partition twice, then the whole chip, into backup/<time>/
python3 scripts/verify-backup.py backup/<time>
tools/usb-flash.sh                  # flashing mode again
tools/uboot-send.sh "l2nand -m 83"  # writes StockRoot; never run l2nand without -m
```

Keep `backup/<time>/` in two places and never share it: it holds your speaker's own keys and calibration, which exist
nowhere else. Then power-cycle the speaker. It opens an unencrypted access point `HK Invoke_XXXXXX`; connect the PC to
it and put the speaker into your Wi-Fi:

```sh
scripts/wifi-setup.sh "<your SSID>" --pass-file FILE    # passphrase from the first line of FILE
```

Put the PC back into your network and look up the speaker's address in your router. `adb connect <ip>:5555 && adb shell
id` must print `uid=0(root)`.

### 4. Install Afterparty

```sh
./install.sh
```

The installer asks for the speaker's address and your SSH key and explains every step. On a freshly flashed speaker it
connects over adb, sets up SSH (key only) and the autostart, copies the programs, closes adb for good, restarts the
speaker and checks the result (`scripts/verify-install.sh`). It also asks for a web password; if you set none, it
makes one up and shows it once at the end. Without questions: `./install.sh --non-interactive --ip <ip> --key
~/.ssh/id_ed25519.pub --no-tidal` (web password from a file: `--web-password-file FILE`). From then on the speaker
trusts Afterparty's update key (`docs/release-key.pub`).

### 5. Join Home Assistant over ESPHome

1. Open `http://<speaker-ip>/` and sign in. A setup card asks how Home Assistant connects (choose **ESPHome**) and
   for the name and room, and for a new password while the speaker still has the default one. Then open the **Home
   Assistant** page.
2. There, under **Voice assistant (Assist)**, enter **Home Assistant address (IP)** and save. Until it is set the
   ESPHome port stays closed. For voice, also switch **Enabled** on and pick the microphone `afterparty_mic`.
3. Press **Show ESPHome key** and copy the key.
4. In Home Assistant the speaker shows up under *Settings > Devices & services* as a discovered ESPHome device. If it
   does not, add the integration **ESPHome** by hand with the speaker's address and port 6053. Enter the key.

Afterparty needs no Home Assistant actions from the device, so the ESPHome option that allows them can stay off. More
(German): [docs/HOMEASSISTANT.md](docs/HOMEASSISTANT.md).

### Switching from Leuchtfeuer

On an Invoke that runs Leuchtfeuer, run Afterparty's installer from your
clone. Use the SSH key that already works on the speaker, and give it Afterparty's update key:

```sh
./install.sh --ip <ip> --key ~/.ssh/id_ed25519.pub --update-key docs/release-key.pub
```

It updates over SSH. First it moves `/data/leuchtfeuer` to `/data/afterparty`, together with the settings, pairings,
the Spotify login and the keys; a power cut during the move is finished at the next start. From then on the speaker
accepts only Afterparty's packages. The update button in Leuchtfeuer's web interface cannot make this switch: it takes
only Leuchtfeuer's packages.

In Home Assistant, add the speaker over ESPHome (step 5) or with Afterparty's own integration
([docs/HOMEASSISTANT.md](docs/HOMEASSISTANT.md)), then remove the Leuchtfeuer integration. The speaker withdraws its
old MQTT entities and announces new ones, so check automations that use them.

The move is covered by the test suite and ran on a speaker with an earlier Afterparty release, but it has not been run
from a Leuchtfeuer install yet. On a Linux computer the move does not apply: stop and disable `leuchtfeuer.service`,
install Afterparty as below, and carry the settings over with a backup from the old web interface, restored in the new
one. Then check that `UPDATE_PUBKEY` in `/opt/afterparty/config` is Afterparty's key. That path is not tested either.

### Updating later

```sh
git pull && ./build.sh --no-tidal && ./install.sh --ip <ip> --key ~/.ssh/id_ed25519.pub
```

Only changed files are sent, and the settings on the speaker stay. A signed package can also go to one or more speakers
with `scripts/rollout.sh --package <package> --key ~/.ssh/id_ed25519.pub <ip>`. If a service keeps failing within 10
minutes of an update, the speaker goes back to the previous version by itself. The release check in the web interface
is off unless the config says `UPDATE_CHECK="on"`; it looks at Afterparty's releases on GitHub, of which there are none
yet.

### Any Linux

Raspberry Pi, mini PC or an old laptop with systemd and ALSA; everything else is in [docs/INSTALL.md](docs/INSTALL.md):

```sh
git clone https://github.com/framefilter/afterparty.git && cd afterparty
tools/build-generic.sh arm64 && tools/make-release.sh --target generic --arch arm64
# on the device, with the package from dist/:
mkdir ap && tar -xzf afterparty-*-generic-arm64.tar.gz -C ap && sudo sh ap/setup.sh --name Kitchen
sudo apt install alsa-utils librespot shairport-sync gmediarender     # the receivers you want
```

Then open `http://<device>:8080/`. To update, build a newer package and run its `setup.sh` again.

## Development

- Tests without a device: `tests/run.sh` (Go with the race detector, shell, the sound plugin, the web interface, the Home
  Assistant integration; it starts with the structure limits, `tools/structure-check.py`). On a device: `scripts/smoke.sh`.
- The CI exactly as GitHub runs it, in the same pinned image: `tools/ci-local.sh` (add `sendspin` for the sendspin-cli
  build and its tests under qemu). How the pipeline works: FORK_NOTES.md, section "CI".
- Demo mode for screenshots (no device, demo data "Studio Weber"): `demo/start.sh`.
- Releases: one package per target, signed offline with Afterparty's key; the steps are in [RELEASE.md](RELEASE.md).

## Legal

- The receivers (librespot, gmrender-resurrect, sendspin-cli, sendspin-go, shairport-sync, snapclient, BlueZ, bluez-alsa, …) keep their own
  licences; on the Invoke `build.sh` fetches the exact sources by tag or commit, elsewhere they come from your distribution.
- The Cast receiver is an **independent emulation** of the Cast protocol, no Google software.
- Sendspin: sendspin-cli connects with the current, encrypted protocol; sendspin-go (without a server set, or with
  `SENDSPIN_CLIENT="go"`) uses the legacy unencrypted dialect, for which Music Assistant shows a notice.
- Release packages contain no vendor firmware and no Tidal; updates from the web interface are accepted only with a valid
  Ed25519 signature (`UPDATE_PUBKEY`), and a failing update is rolled back.
- Invoke: flashing can brick the speaker, and Tidal Connect is not licensed for it – see [INVOKE.md](docs/INVOKE.md#risks).

## License

MIT, see [LICENSE](LICENSE) (copyright of the original author of Leuchtfeuer; Afterparty's changes are under the same
licence).
Third-party programs shipped in the packages: [THIRD_PARTY.md](THIRD_PARTY.md). This covers the code and documentation of this repository; the programs it builds and installs
and any vendor firmware keep their own licences and terms.

## Credits

[coggy9/HKHacking](https://github.com/coggy9/HKHacking) (StockRoot image and flashing procedure for the Invoke),
[librespot](https://github.com/librespot-org/librespot), [gmrender-resurrect](https://github.com/hzeller/gmrender-resurrect),
[Sendspin](https://github.com/Sendspin) (sendspin-cpp, sendspin-cli, sendspin-go), [shairport-sync](https://github.com/mikebrady/shairport-sync),
[Snapcast](https://github.com/badaix/snapcast), [BlueZ](https://www.bluez.org/), [bluez-alsa](https://github.com/arkq/bluez-alsa),
[dropbear](https://matt.ucc.asn.au/dropbear/dropbear.html), [TonyTromp/tidal-connect-docker](https://github.com/TonyTromp/tidal-connect-docker).
