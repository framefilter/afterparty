# What Afterparty does

The full list of what Afterparty does on the Harman Kardon Invoke. The [README](../README.md) has the short version
and the install steps; [INVOKE.md](INVOKE.md) has the speaker-specific details, settings and troubleshooting.

## Receivers

After the install the speaker shows up under its name (at first "HK Invoke") in:

| What | How | Notes |
|---|---|---|
| **Spotify Connect** | [librespot](https://github.com/librespot-org/librespot) | off by default. Works with some Premium accounts only: Spotify refuses librespot the audio keys of more and more accounts, and then every track is skipped ([librespot issue 1649](https://github.com/librespot-org/librespot/issues/1649)). No fix is known; use AirPlay or Music Assistant instead |
| **UPnP / DLNA renderer** | [gmrender-resurrect](https://github.com/hzeller/gmrender-resurrect) | off by default; works with apps such as Symfonium, BubbleUPnP, foobar2000 |
| **Sendspin** (Music Assistant) | [sendspin-cli](https://github.com/Sendspin/sendspin-cpp-cli) (sendspin-cpp) when a Sendspin server is set, otherwise [sendspin-go](https://github.com/Sendspin/sendspin-go) | sendspin-cli speaks the current protocol with encryption; sendspin-go only the unencrypted "legacy" dialect, for which Music Assistant shows a notice |
| **AirPlay** (AirPlay 1) | [shairport-sync](https://github.com/mikebrady/shairport-sync) | iPhone, iPad, Mac; optional password |
| **Google Cast** (audio) | own receiver (`src/castrecv`), an independent implementation of the protocol | for senders that don't verify the device with Google: Music Assistant, Home Assistant, VLC, pychromecast. Off by default, because the Cast protocol has no login; switch it on under System > Services |
| **Snapcast** (optional) | [snapclient](https://github.com/badaix/snapcast) | multiroom in sync with other Snapcast speakers; off by default, needs your snapserver |
| **Bluetooth A2DP sink** | BlueZ, bluez-alsa and an own agent (`src/btagent`) | pairing window from the button, the web interface or Home Assistant; remembers pairings; the phone's volume and the knob stay in sync |
| **Tidal Connect** (optional) | proprietary iFi program | opt-in when you build: not licensed for this speaker, never in a release package, see [INVOKE.md](INVOKE.md#risks) |

The sound can also go out to a Bluetooth speaker instead of the built-in one (Speaker > Output).

## Home Assistant and voice

- **ESPHome device**, through Home Assistant's built-in ESPHome integration (no extra integration to install):
  - media player (volume, mute, play/pause/stop, media and announcements);
  - voice assistant with the wake word detected on the speaker, timers, announcements and follow-up questions;
  - station, start-up sound and update channel selects, and an update entity;
  - switches for mute (the microphone), Bluetooth pairing and Bluetooth, the light ring as a light, a sleep timer;
  - sensors: Wi-Fi signal and loss, temperature, active source, next alarm, alarm state, running timers, now playing
    (title, artist), last boot;
  - buttons: briefing, stop all, chime, door bell, beep, listen, alarm off and snooze, timer off, restart, and a number
    that starts a timer;
  - the speaker's own buttons as events (short, double, triple and long press) for automations.
- **Wake word** on the speaker with microWakeWord models: "Hey Jarvis", "Okay Nabu" or your own; up to two at once.
  Until the wake word, the sound stays on the speaker. The speaker can also listen only after a button press.
- **Logs in Home Assistant:** turn on "Subscribe to logs from the device" in the options of the ESPHome integration. By
  default Home Assistant takes only warnings and errors; for everything, set the log level of
  `homeassistant.components.esphome` to `info`. Passwords, keys, names and what was said are removed first. Unusual messages of the Linux kernel are
  included as warnings: after a crash they can be the only trace.
- **ESPHome port** 6053: encrypted, with the key Home Assistant sets when it adds the speaker.

Setup: [README](../README.md#connect-to-home-assistant).

## The speaker's hardware

- The **volume knob** controls all sources.
- The **Bluetooth button** opens a 5-minute pairing window; otherwise the speaker is invisible to new phones.
- The **mic button** and the other buttons can be mapped to actions; the button page also shows what each button
  reports, so you can map it.
- The **light ring** works as a music visualizer, a lamp, a sunrise light for alarms and a timer display, and as a light
  in Home Assistant.
- The speaker's own **start, error and pairing sounds** can be replaced.
- The **microphones** feed the voice assistant.

## Web interface

At `http://<speaker-ip>/` (port 80), with optional HTTPS (own certificate, or Let's Encrypt over the DNS challenge),
light and dark design, English and German, and live updates. On the first start a setup card asks for a password,
how Home Assistant connects, and the name and room.

- **Now playing** (title and artist from Spotify, AirPlay, Bluetooth, Cast and web radio) and volume
- **Web radio** with a station search (radio-browser.info) and favourites on buttons
- **Alarms** (fade-in, snooze, radio, beeps or any stream address, skip once, fade out),
  **timers** and a **sleep timer**
- A **morning briefing**: greeting, weather (°C or °F), calendars (ICS, also waste collection),
  news podcasts, Home Assistant templates; spoken through Home Assistant's text-to-speech; also as an alarm sound
- **Sound** (bass, treble, loudness, night mode, applied at once) and **room correction** measured with your phone
- **Source rules** (the newest source plays, the others pause), **volume limits** and a start volume per source
- **Announcements** over the music (text-to-speech, door bell)
- The **Wi-Fi guard**, which measures the real link quality and switches to a clearly better access point of the same
  network
- **Services on and off**, **backup and restore**, a **diagnostics package**, **signed updates with automatic
  rollback**
- **Erase all settings**, also by holding the reset button: erases every setting and the Wi-Fi,
  keeps the installed Afterparty; then set the speaker up again and add it to Home Assistant again. Read the warning in
  the [README](../README.md#erase-all-settings) first
- An overview of **other Afterparty speakers** (copy settings, start updates)
- **API keys**, **SSH keys**, **Prometheus metrics**, a **live log**, **syslog** forwarding
- **Sounds:** one list of everything the speaker plays (start-up, Bluetooth, wake word, alarm, timer, chime, door bell,
  beep); replace any of them with your own file. The sound after the wake word can be off, also in Home Assistant

The web interface sends strict security headers and checks the origin of every request. Streams reconnect by
themselves; an alarm whose station fails rings with the built-in tone. An optional hardware watchdog restarts a hung
speaker. The API: [API.md](API.md).

## Security on the speaker

SSH takes keys only (own dropbear), the open root shell on port 5555 (adb) is closed for good, and a firewall lets in
only the ports in use. Harman's cloud services (Cortana, OTA updates, crash upload) and the vendor Bluetooth stack are
switched off. Updates are accepted only with a valid Ed25519 signature of the release key in the speaker's config
(`UPDATE_PUBKEY`), and a failing update is rolled back. The Invoke's own 2018 system can't be updated:
[INVOKE.md](INVOKE.md#the-devices-old-system-software-important) lists what remains and what that means for your
network.

## How it works

A small supervisor (`hook.sh`, started at boot through the speaker's `dnsmasq`) starts and watches the receivers, sets
up the firewall and SSH, and keeps time. **afterpartyd** serves the web interface and the API, and runs alarms,
timers, the briefing, Home Assistant and the volume. All sources play into one ALSA chain with per-source controls,
the sound plugin and the visualizer tap, which ends at the speaker's DSP and amplifier. Details:
[ARCHITECTURE.md](ARCHITECTURE.md).

## Development

- Tests without a speaker: `tests/run.sh` (Go with the race detector, shell, the sound plugin, the web interface, the
  Home Assistant integration, the ESPHome API). On a speaker: `scripts/smoke.sh`.
- The CI as GitHub runs it, in the same pinned image: `tools/ci-local.sh`. How the pipeline works: FORK_NOTES.md,
  section "CI".
- Demo mode for screenshots, without a speaker: `demo/start.sh`.
- Releases are signed offline with Afterparty's key; the steps are in [RELEASE.md](../RELEASE.md).
