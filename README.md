<p align="center"><img src="docs/logo.svg" alt="Afterparty" width="600" height="200"></p>

<p align="center"><em>A Home Assistant voice satellite and network speaker for the Harman Kardon Invoke</em></p>

> **Built on the HKHacking jailbreak.** Afterparty starts where [coggy9/HKHacking](https://github.com/coggy9/HKHacking)
> leaves off: its "StockRoot" rooted firmware image and its flashing procedure open the Invoke, and Afterparty is
> installed on top. Harman's reflashing tools reached the community through HKHacking's
> [HarmanFlash release](https://github.com/coggy9/HKHacking/releases/tag/HarmanFlash), first shared by Reddit user
> theace69 and later posted on Harman's support website.

## What it does

Afterparty is new software for the Harman Kardon Invoke, the discontinued Cortana speaker. It turns the Invoke into
a voice assistant for your own Home Assistant and a speaker for your music apps.

- **Talks to Home Assistant.** Say "Hey Jarvis" or "Okay Nabu" (or your own wake word) and ask Home Assistant's
  voice assistant. The speaker hears the wake word itself and sends only your question on. Home Assistant adds it
  through its built-in ESPHome integration, as a media player with voice, timers and announcements.
- **Plays your music.** The Invoke shows up as a speaker in:
  - AirPlay on iPhone, iPad and Mac
  - Music Assistant, over Sendspin
  - Google Cast for audio from Music Assistant, Home Assistant and VLC (switch it on under System > Services)
  - UPnP/DLNA apps such as BubbleUPnP and Symfonium (switch it on under System > Services)
  - Bluetooth: press the Bluetooth button and pair your phone; it reconnects by itself later
  - Snapcast, for multiroom in sync with your other Snapcast speakers
  - Spotify Connect, only with some Premium accounts and off at first: Spotify blocks this kind of player for more and more
    accounts, and then every track is skipped. Spotify through AirPlay or Music Assistant does not depend on this
- **Uses the hardware.** The volume knob sets every source. The light ring shows the music, works as a lamp, brightens
  like a sunrise before an alarm, fills up as a timer runs, and is a light in Home Assistant. Each button can be
  mapped to an action.
- **Wakes you up.** Alarms fade in, snooze and play web radio. Timers, a sleep timer,
  and a spoken morning briefing with weather, calendar and news.
- **Has a web interface** at `http://<speaker-ip>/`: now playing, web radio with station search, sound and room
  correction, alarms, Home Assistant setup, backup. English or German, optionally HTTPS.
- **Updates itself from Home Assistant.** New versions show up in Home Assistant and in the web interface, and install at
  night by themselves if you switch that on. The speaker takes only packages signed with Afterparty's key, and goes back
  to the previous version on its own if a service keeps failing after an update.
- **Locks the speaker down.** Harman's cloud services go off. SSH takes keys only, the open root shell (adb) is
  closed, and a firewall lets in only the ports in use.

Every receiver and setting in detail: [docs/FEATURES.md](docs/FEATURES.md).

## What you need

- A Harman Kardon Invoke.
- For the install: a Linux PC and the [Afterparty flasher](https://github.com/framefilter/afterparty-flasher), which lists
  the rest. Flashing can brick the speaker.
- A WPA2 Wi-Fi you trust (2.4 or 5 GHz), such as a guest or IoT network that Home Assistant can reach. Harman's 2018 system
  stays underneath and gets no security fixes ([details](docs/INVOKE.md#the-devices-old-system-software-important)).
- Home Assistant with its ESPHome integration (built in) and, for voice, an assistant set up under *Settings > Voice
  assistants*.

## Install

Use the [Afterparty flasher](https://github.com/framefilter/afterparty-flasher). It leads you through all of it: backup,
flash, Wi-Fi and Afterparty itself. There is nothing to build.

The package is on the [releases page](https://github.com/framefilter/afterparty/releases): take the newest finished version.
The one called *beta* is for testing.

Already running Afterparty? See [Updates](#updates).

To build Afterparty yourself: [docs/BUILDING.md](docs/BUILDING.md).

## Connect to Home Assistant

1. In Home Assistant, open *Settings > Devices & services*. The speaker is listed there as discovered. Click **Add**.
   Home Assistant sets the encryption key itself, then asks for the room.
2. Say "hey Jarvis". The voice assistant is on once the speaker is added; it needs an assistant in Home Assistant.

There is no address, key or token to enter. If the speaker is not listed, check that it is in the same network as Home
Assistant, or add the **ESPHome** integration by hand with the speaker's address.

A speaker installed for Home Assistant keeps its own web page off. The switch *Web page* in Home Assistant turns it on
(the first time, press a button on the speaker while its ring twinkles);
*Web page password* then shows its password, and *New web page password* makes a new one. Set your own on the page and
Home Assistant no longer shows or replaces it. Without Home Assistant, *Erase all settings* brings the page back.

Spotify Connect, AirPlay, DLNA, Google Cast, Sendspin, Tidal Connect and Snapcast each have a switch in Home Assistant, as
far as they are installed.

**SSH** (a command line on the speaker) is off once the installer has finished. You need it only to update with `install.sh`
and for `uninstall.sh`: turn it on with the switch *SSH* in Home Assistant, or on the web page under *System > Access &
logs* (asks for the web password). It never turns on by itself. Updates from the web page and from Home Assistant work without it.

The ESPHome option that lets the device run Home Assistant actions can stay off; Afterparty doesn't need it.

### Wi-Fi setup over Bluetooth (experimental)

A speaker without a Wi-Fi also offers itself to Home Assistant over Bluetooth: Home Assistant asks for your Wi-Fi name and
password and passes them on. **This is experimental.** It worked on a speaker with an earlier version, was broken in a later
one, and has not been tried again since the fix. The safe way is the flasher, which puts the speaker on the Wi-Fi itself.

If it fails or hangs, the installed software is not affected. In this order:

1. Look in your router's device list. The speaker may be on your Wi-Fi even if Home Assistant showed an error. Then add it as
   above.
2. Close the window in Home Assistant, wait a minute and try once more. If the speaker is not offered again, restart Home
   Assistant.
3. Leave Bluetooth out of it: connect a PC to the speaker's own network `HK Invoke_XXXXXX` and run `scripts/wifi-setup.sh`
   ([how](docs/BUILDING.md#wi-fi)).
4. No such network? Unplug the speaker, plug it back in and wait 3 minutes. If it still isn't there, hold the mic button for
   5 seconds.

> **Warning:** don't press the reset button (the pinhole) to fix this. Without a Wi-Fi, a short press can run Harman's own
> reset, which deletes Afterparty. If that happened, install again with the flasher.

## Updates

Home Assistant shows a new version on the speaker's device page: click **Install**. The sound stops for a moment, and the
speaker keeps its settings. The web page offers it too, under *System > Backup & update*.

The speaker looks for new versions once a day on this project's releases page (`UPDATE_CHECK="off"` in its config stops
that). A test version looks for test versions, a finished version for finished ones; *Update channel* in Home Assistant
changes that. A speaker with a test version from before v1.0.4-149 does not look by itself yet and needs one update by hand
([docs/BUILDING.md](docs/BUILDING.md#update-over-ssh)); v1.0.4-149 needs *Update channel* set to *beta* once.

### Switching from Leuchtfeuer

On an Invoke that runs Leuchtfeuer, run Afterparty's installer from your
clone with the SSH key that already works on the speaker, and give it Afterparty's update key:

```sh
./install.sh --ip <speaker-ip> --key ~/.ssh/id_ed25519.pub --update-key docs/release-key.pub
```

It updates over SSH. First it moves `/data/leuchtfeuer` to `/data/afterparty`, together with the settings, pairings,
the Spotify login and the keys. From then on the speaker accepts only Afterparty's packages. In Home Assistant, add
the speaker over ESPHome as above, then remove the old integration and check automations that used its entities.
This switch has not been run on a speaker with the original yet.

## Erase all settings

To start over or give the speaker away, either hold the **reset button** (the pinhole) for about 10 seconds while the
speaker is running, until the light ring turns red and runs down (any button cancels), or use **System > Backup &
update > Erase all settings** in the web interface, which asks for the web password again.

> **Warning:** the speaker stays on its current Afterparty firmware: nothing is reinstalled or downgraded. All
> settings are erased, so you set it up again afterwards: Wi-Fi, the web password, and adding it to Home Assistant

It erases the Home Assistant pairing and ESPHome key, the web password, sign-ins and API keys, every setting, your own
wake words and sounds, Bluetooth pairings, the Spotify and other service logins, certificates, SSH keys, logs, the
network name and the Wi-Fi. It keeps the installed software with its update rollback copy, and Harman's device data
(calibration, MAC address). The speaker restarts and opens its setup network `HK Invoke_XXXXXX`; if it doesn't, hold
the mic button for 5 seconds. Then:

1. Put it on your Wi-Fi: connect a PC to that network and run `scripts/wifi-setup.sh` from a copy of this repository
   ([how](docs/BUILDING.md#wi-fi)).
2. Open `http://<speaker-ip>/` (or `http://invoke.local/`): the page asks for a new web password. Press a button on the
   speaker when it says so; then the setup card starts.
3. In Home Assistant, delete the old device, then add it again as in [Connect to Home Assistant](#connect-to-home-assistant)
   (it has a new key).

If something could not be erased, or the Wi-Fi stayed, the speaker keeps running on its network and the web interface
says so after you sign in; try again from there.

## If an update went wrong

The speaker goes back to the previous version by itself if the new one keeps failing in its first 10 minutes. By hand:
*System > Backup & update* on the web page, or press the **reset button** (the pinhole) five times within 10 seconds. The
button works even when Afterparty's own program is dead, and keeps all settings. It needs a previous version on the speaker, so
it does nothing after the first install until the first update. (The button way has not been tried on a speaker yet.)

> **Warning:** wait at least 3 minutes after plugging the speaker in, and press only while it is on your Wi-Fi. Before
> Afterparty has started, a short press runs Harman's own reset, which deletes Afterparty.

## Uninstall

SSH must be on (see [Connect to Home Assistant](#connect-to-home-assistant)).

```sh
./uninstall.sh --ip <speaker-ip> --key ~/.ssh/id_ed25519.pub
```

It removes the autostart, deletes `/data/afterparty` (programs, settings, passwords, pairings, logs; `--keep` leaves it) and
restarts the speaker. The speaker then runs plain StockRoot again, **with its open root shell (adb) on port 5555 and
Harman's services back on**. This script has not been run on a speaker yet. It does not bring back the
factory firmware.

## Known limits

- **The old system underneath stays.** Harman's 2018 Linux gets no security fixes, and Afterparty can't replace it. Keep
  the speaker on a network you trust and never open it to the internet
  ([details](docs/INVOKE.md#the-devices-old-system-software-important)).
- **Security has limits too:** who can control the speaker, what *Mute* does, and what it connects to on the internet is in
  [SECURITY.md](SECURITY.md).
- **Voice needs Home Assistant.** The speaker hears the wake word itself; everything after it is Home Assistant's work.
- **AirPlay is AirPlay 1**, so no AirPlay multiroom. For multiroom use Snapcast or Music Assistant.
- **Cast works with Music Assistant, Home Assistant and VLC**, not with apps that check for a Google-certified device.
- **Anyone on your network can play music on it**, as with most network speakers. AirPlay can have a password, and each
  receiver can be switched off under System > Services.
- **Tidal Connect is only there if you build from source** and choose it in the installer. It is a proprietary program
  that may not be passed on, so signed packages don't contain it.
- **The reset button is Harman's until Afterparty has started.** For the first moments after power-on, and possibly for
  as long as the speaker has no Wi-Fi, a short press still runs Harman's own reset, which deletes Afterparty.
- **Wi-Fi setup over Bluetooth is experimental** ([what to do if it fails](#wi-fi-setup-over-bluetooth-experimental)).
- **Not yet run on a speaker:** Erase all settings, the switch from
  the original project and the uninstall script. They are reviewed and tested without the hardware.

## Where this comes from

Afterparty started from [Leuchtfeuer](https://github.com/shrippen/leuchtfeuer) by shrippen. Their reverse-engineering
and firmware work is what made these speakers usable at all, and everything here builds on it. Thank you.

This fork puts Home Assistant voice first and adds hardening. It isn't a replacement for the original or a
criticism of it. If you want the original, use Leuchtfeuer.

Afterparty is based on Leuchtfeuer v1.0.4 and is not affiliated with or endorsed by its author. What this fork does
differently and why: [FORK_NOTES.md](FORK_NOTES.md). Please report problems with Afterparty
[here](https://github.com/framefilter/afterparty/issues), not upstream.

### How to verify

This repository's history starts with the original project's commits up to its tag `v1.0.4`, with their authors and
dates. The tools for flashing the speaker were taken out of all of them (that is the job of a separate install tool), as
were links to coding sessions in 8 commit messages, so the commit IDs differ from the original's. `5cd3dc0` here stands for
the original's `v1.0.4`. Every change Afterparty made comes after it. To check the base and read every change:

```sh
git remote add upstream https://github.com/shrippen/leuchtfeuer
git fetch upstream --tags
git diff v1.0.4 5cd3dc0 --stat          # only the flashing tools are missing
git log --reverse 5cd3dc0..main         # every change since, oldest first; add -p for the diffs
git diff v1.0.4 main --stat             # all differences from v1.0.4, file by file
```

The end of that series is the tested state; the commits in between were not each built and tested on their own.

## Credits and license

Afterparty builds on [coggy9/HKHacking](https://github.com/coggy9/HKHacking) (the StockRoot image and the flashing
procedure), [librespot](https://github.com/librespot-org/librespot),
[gmrender-resurrect](https://github.com/hzeller/gmrender-resurrect), [Sendspin](https://github.com/Sendspin),
[shairport-sync](https://github.com/mikebrady/shairport-sync), [Snapcast](https://github.com/badaix/snapcast),
[BlueZ](https://www.bluez.org/), [bluez-alsa](https://github.com/arkq/bluez-alsa),
[dropbear](https://matt.ucc.asn.au/dropbear/dropbear.html), the
[ESPHome wake word models](https://github.com/esphome/micro-wake-word-models) and
[TonyTromp/tidal-connect-docker](https://github.com/TonyTromp/tidal-connect-docker).

MIT, see [LICENSE](LICENSE) (copyright of the original author of Leuchtfeuer; Afterparty's changes are under the same
licence). The programs it builds and installs keep their own licences: [THIRD_PARTY.md](THIRD_PARTY.md). Release
packages contain no Harman or Marvell firmware. The Cast receiver is an independent implementation of the protocol,
not Google software.

Afterparty's changes were made with AI assistance: every commit since v1.0.4 names Claude (Anthropic) as co-author.
