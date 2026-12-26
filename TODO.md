# To do

The one list of open work on Afterparty. New items go here, nowhere else; background and decisions are in
[FORK_NOTES.md](FORK_NOTES.md). The numbers (B5, C11, ...) are the ones used there and in commits. An item is deleted
in the commit that finishes it, and what was done goes to `CHANGELOG.md` or `FORK_NOTES.md`.

## Before the first release

- [ ] **B14** First install over adb on a fresh Invoke, start to finish without a workaround. It ran through once, but the
  speaker's address changed on the way and the final check looked at the old one; repeat with the fixes.
- [ ] **D5** Replace the two screenshots on the project page (`docs/overview.webp`, `docs/settings.webp`): they still show the
  original project. Take them from the new web page.
- [ ] **T1** On a new speaker: Erase all settings by the reset button and from the web page (afterwards the setup
  network is back and Afterparty still installed), set it up again, everyday use, two speakers hearing one wake word.
- [ ] **T2** On a new speaker: a good update installs, a badly signed one is refused, one that never starts is rolled
  back; the switch from the original project; `uninstall.sh`.
- [ ] **T3** `build.sh` from a fresh clone in one go. Every part except Tidal has been built from a fresh clone, one script
  at a time, with rootless podman; open: `build.sh` start to finish, and the same with Docker.
- [ ] **B10** Release signing stays with the project's key file (decided; no hardware keys). Open: a second copy of it in a
  safe place, and written steps for replacing a lost one.
- [ ] **B11** Reproducible packages: two builds of a version give the same file.
- [ ] **D1** Flashing mode: find out when exactly to press mic-off four times (`docs/INVOKE.md` says how to tell whether
  it worked, not the timing). Better still, only once: the vendor's ramdisk has a script that restarts the speaker into
  USB mode without buttons (`reboot_usb.sh`); try it between backup and flash.
- [ ] **D3** Describe the way into flashing mode without buttons from the running system. It worked from the backup ramdisk on
  the first speaker and from the running system on the second (steps in docs/RESEARCH-NOTES.md).

## Installing and setup

**The test for all of this:** after the flash, someone who has never seen this project plugs the speaker in. Home Assistant
or a phone finds it. They pick their Wi-Fi, type its password, click *Add*, choose a room from a list and say "hey Jarvis",
and it answers. No terminal, address, port, key, token or web page, and no step where nothing visibly happens. If something
is missing, the speaker or Home Assistant says what. Order: I4, I3, I2, I6, I1.

- [ ] **I1** Installing Afterparty must not need Docker or podman. Today a fresh clone builds everything itself, which
  needs Docker and Go, because there is no published release for `--prebuilt`; `--prebuilt` and `--package` do without
  Docker but still need Go to check the signature. Possible way, not decided: publish signed releases and make the
  package the normal path, and check the signature without Go. Building from source may keep needing containers.
- [ ] **I2** (high priority) Setup over Bluetooth Low Energy (Improv), from Home Assistant or a phone. Shown on a speaker:
  the chip advertises, and Home Assistant's Improv library sends Wi-Fi details and gets the answers (9 of 10 runs with a
  test program; short drops are normal, so the service must take a repeated command). As with Home Assistant Voice, the
  Wi-Fi password crosses the air unencrypted for a moment. The service is written (FORK_NOTES.md, "Wi-Fi setup over
  Bluetooth"); as with Home Assistant Voice, a press on the speaker allows it. Open, in this order:
  - on a speaker without any Wi-Fi: do button presses arrive and does the ring show our light, does Bluetooth come up, does the vendor's setup page take the details, does a wrong
    password give a clear answer, and does Home Assistant go on to *Add* by itself; then a phone;
  - mention it in README and INVOKE once it has worked;
  - Afterparty written over USB in the same session as the image, which also removes the time with an open adb port.
  The vendor's setup network stays as the fallback.
- [ ] **I4** (high priority, before v1.1.0) Home Assistant finds the speaker by itself and adds it like any ESPHome device,
  with nothing to type, and voice is on afterwards. Works against a stock Home Assistant with a simulated speaker. Open: try
  it on a real speaker, also with a second one in the network.
- [ ] **I5** Stop accepting the encryption key over the unencrypted first connection once ESPHome does (announced for
  2027.2.0). Only Home Assistant versions that do not yet know pairing with the all-zero key send it that way; newer ones,
  2026.9 included, send it encrypted. Until then someone already on the network who listens at that moment could read it.
- [ ] **I3** Choose the room after Home Assistant is connected, from a dropdown of its real areas. Home Assistant's own voice
  wizard does this right after *Add* (checked with a simulated speaker), so nothing of ours is needed. Open: see it once on a
  real speaker.
- [ ] **I6** (requested) `install.sh` asks early on how the speaker will be used: 1 with Home Assistant, 2 on its own. No
  preselected answer; `--ha` and `--solo` skip the menu.
  - With Home Assistant: the ESPHome connection is on and announced; the web page is off (the switch *Web page* in Home
    Assistant exists already) and its password is not asked for; no room question; the last screen says to open Home
    Assistant and click *Add*.
  - On its own: that connection is off, not announced and its port closed; no Home Assistant questions or hints; the last
    screen lists the apps that are on. Music Assistant (Sendspin) starts off, with a switch on the web page.
  - `--non-interactive` without a flag stops a first install and names both. Both flags together are an error. An update
    keeps the speaker's choice unless a flag changes it.
  - One setting for the installer, the first run, the web page and setup over Bluetooth. People read "Home Assistant", not
    "ESPHome".

## Later

- [ ] **B5** Night install: refuse while a timer runs or an alarm is due within 30 minutes, and check again just before
  applying. Automatic installs stay off until then.
- [ ] **B7** Remove the vendor's OTA and first-setup logs from `/data` once.
- [ ] **B8** Low findings of the review still open: REL-11, -12, -13, -17, -18.
- [ ] **B9** Media decoders and sendspin-cli without root by default on the Invoke (`install.sh`).
- [ ] **B18** `disable-hook` should leave a way in (adb or vendor SSH). Matters to developers only.
- [ ] **C11** On the switch to ESPHome, revoke the API keys nobody uses any more, or warn about them (code half).
- [ ] **L1** Wake word labels in Home Assistant: an own model shows the phrase as written in its description ("my_word");
  "My Word" would read better. Home Assistant matches the detected phrase to pick the assistant, so label and reported
  phrase must change together, and two models whose phrases differ only in case must still be offered once.
- [ ] **L2** `DRUN_COPY=1` with podman: `podman cp` fails on the hard links in `build/cross-gcc`, so sendspin-cli does not
  build. Only when copy mode is forced or the build itself runs in a container; bind mounts, the default, work.

## Questions for the owner

- [ ] **Q1** Cast: keep it at all? It is the largest part anyone on the network can reach without a password.
- [ ] **Q2** Bluetooth button: should a long press switch Bluetooth on and off, or start pairing?
- [ ] **Q3** Pin or follow updates for the parts not yet decided (`FORK_NOTES.md`, "Version pins").

## Clean up after the first release

- [ ] **X1** The `ignoredSection` entries `holidays` and `mqtt` in `settings_api.go` (older speakers copying settings).
- [ ] **X2** `HASettings.Link` and the `haLink` section accepting `legacy` or empty (kept so a rollback finds `esphome`
  and an older interface can still save).
- [ ] **X3** `migrateAPIKeys` and `apiKeysPurge`, once no speaker from before schema 2 is expected. Keep the `wake` →
  `local` and dropped-item rules longer, since backups can be old.
