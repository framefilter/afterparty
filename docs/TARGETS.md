# Targets: how the Invoke is described

This fork supports one device, the **Harman Kardon Invoke**. The shared code (receivers, web radio, alarms, the briefing,
Home Assistant, the voice satellite, updates) knows no particular device; what the Invoke has on top is described as a
**target**: what it must provide (volume) and which **extensions** it has (buttons, light ring, vendor sounds). The
target is the one place to look for anything that is specific to the Invoke.

| Target | Device | Extensions |
|---|---|---|
| `invoke` | Harman Kardon Invoke (Marvell BG2CD, vendor software "podium"); guide: [INVOKE.md](INVOKE.md) | buttons, ring, vendorSounds, vendorVolume |

The web interface, the Home Assistant entities (ESPHome) and the API follow `device.capabilities`
from `GET /api/status`, so a part that needs an extension (ring card, sunrise light, Speaker > Buttons) is shown only
when the target has it.

The target is described in four places.

## 1. afterpartyd: `src/afterpartyd/target_invoke.go`

`init()` calls `registerTarget(target{…})` (`target.go` has the type and its fields). The Invoke's entry sets, among
others:

| Field | Invoke | Meaning |
|---|---|---|
| `ID`, `Package` | `invoke` | name selected by `AFTERPARTY_TARGET` / `TARGET`; release package `afterparty-<version>-invoke.tar.gz` |
| `MixerCard`, `MirrorCtl` | `0`, `system` | card of the softvol controls; the vendor ALSA control copied into `Afterparty Music` |
| `TempPath`, `WifiIface` | hwmon sensor, `wlan0` | temperature and Wi-Fi interface shown in the status |
| `SoundDirs`, `Cues` | vendor sound folders, cue map | vendor WAV sounds that can be replaced; tones for pairing and other feedback |
| `UpdateFiles` | `podium.conf` | vendor config files a web update may also replace |
| `ZoneLink` | `/data/localtime` | writable link `/etc/localtime` points to (`""` = the OS manages the zone) |
| `OutputKeep`, `StartSound` | I2S output, start chime | keep the output open after first use; the adjustable vendor start sound |
| `newVolume`, `start`, `linkOK` | `audio-ui` over WAMP | volume driver, button and event driver, link shown as connected |
| `buttons`, `ButtonNames`, `ring` | knob buttons, I²C light ring | the extensions |

| Part | Contract |
|---|---|
| `audioCtl` (required) | `Get`, `SetVolume`, `Adjust`, `SetMute`, `ToggleMute`, `OnChange`. Call the `OnChange` callback after **every** change, also changes made on the device itself (knob). On the Invoke the vendor `audio-ui` owns the volume; afterpartyd mirrors its control into `Afterparty Music`. |
| `start` | starts the driver: subscribe to buttons and vendor events, call `a.onButton(name, value)` for a button (the actions, Home Assistant and the bus event `button` follow from that). |
| `ringSpec.writer` | `ringWriter.Write(*ringFrame)`: shows one frame (12 RGB LEDs) for the visualizer, sunrise light, timer and voice scenes. |
| `ringSpec.led` | `ledAPI.Animate(name, repeat)`, `Off()`: logical animations `alarm`, `timer`, `success`, `bt_pairing` (repeated while the pairing window is open), `bt_connected` (and `bt_open` from an older btagent); `bt_closed` and `bt_cancelled` call `Off()`; the Invoke maps them to stock animations and ignores unknown names. |

`target_test.go` checks the Invoke's capabilities and registers a target of its own, without extensions, to test the
interface apart from the Invoke.

## 2. Hook: `targets/invoke/target.sh`

Loaded by the shared `device/afterparty/hook.sh` (and by `apply-update.sh`). It sets defaults and defines the hook's
functions; without a `target.sh` the hook uses neutral defaults (no target name, firewall off, no-op functions).

```sh
TARGET_ID=invoke
TARGET_NAME="HK Invoke"        # device name while DEVICE_NAME is empty (AFTERPARTY_NAME for the services)
TARGET_FIREWALL=on             # default of FIREWALL (chain AFTERPARTY)
export AFTERPARTY_MEDIA_UID=10951   # user of the media player; also _CAST_PLAYER_UID, _SENDSPIN_UID, _UPNP_UID, _SPOTIFY_UID, _AIRPLAY_UID, _SNAPCAST_UID; none = root
TARGET_IFACE=wlan0             # default of WIFI_IFACE ("" = interface of the default route)
TARGET_DBUS=unix:path=/run/dbus/system_bus_socket   # DBUS_SYSTEM_BUS_ADDRESS for the services
TARGET_FW_CLOSE="5555 7777 9998 9999"   # vendor TCP ports dropped even for established connections unless opened
TARGET_DATA_ROOT=/data         # writable data root the vendor resets; its TARGET_DATA_DIRS are kept at 1777
TARGET_BOOT_CHAIN=…            # paths that must stay root-owned and not symlinks; logged once per boot otherwise
target_init(){ …; }            # once at start (bind mounts, restart vendor services)
target_tick(){ …; }            # at the start and when something it looks at has changed (src/keeper/watch.go)
target_settled(){ …; }         # false: call target_tick again in 30 s although nothing changed
target_fw_rules(){ …; }        # extra iptables rules, one per line (the setup AP on p2p0)
target_net(){ …; }             # network ready? Called until it succeeds, then every 6 h; the clock is set after it
target_update_note(){ …; }     # apply-update.sh: "apply" (in the stage directory, before replacing) or "rollback"; note whether podium must restart
target_update_restart(){ …; }  # apply-update.sh: restart podium if noted (after the services are restarted)
target_quiet_on(){ …; }        # <seconds> [boot]: silence the vendor start sound and animation for that long
target_quiet_off(){ …; }       # end the quiet start
```

The Invoke starts the hook from a dnsmasq hook (`targets/invoke/boot.sh`), which runs `hook.sh --firewall`
synchronously first (sets the firewall chain only and returns), so the speaker is never reachable without it.

## 3. Audio: `targets/invoke/asound-target.conf` and `target.env`

The shared chain (`device/afterparty/asound-music.conf`: source PCMs, tap, EQ, `Afterparty Music`,
`Afterparty Announce`) ends at `@OUT@`. `scripts/assemble.sh` puts `asound-target.conf` in front (on the Invoke it
includes the vendor `/etc/asound-product.conf`, loads the `bluealsa` plugin and defines the microphone) and fills in the
placeholders from `target.env`:

```sh
DIR=/data/afterparty         # installation directory (@AFTERPARTY_DIR@, LADSPA path)
OUT=volmix_music             # PCM the chain plays into: the vendor dmix to the DSP, 48 kHz
CARD=0                       # card of the softvol controls
```

`OUT` is only the **default** of `afterparty_sink`; the user can switch to another sound card or a Bluetooth speaker in
the web interface (`output.conf`, see ARCHITECTURE.md > Output).

## 4. Services and package: `targets/invoke/services/`, `targets/invoke/assemble.sh`

Shared services (`device/afterparty/services`) find their programs via `PATH` (`$AFTERPARTY_DIR/bin` first) and
declare them with `# requires:`. Services only the Invoke has (its BlueZ build, D-Bus and Tidal) are in
`targets/invoke/services/`. `targets/invoke/assemble.sh` is sourced by `scripts/assemble.sh` with `S` (staging
directory), `d`, `t` and `TIDAL` and copies the programs and system files of the Invoke.

## Checks

- `sh tests/hook_test.sh`, `sh tests/apply_update_test.sh`, `cd src/afterpartyd && go test ./...`
- On the speaker: `scripts/smoke.sh`.
