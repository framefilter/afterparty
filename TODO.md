# To do

The one list of open work on Afterparty. New items go here, nowhere else; background and decisions are in
[FORK_NOTES.md](FORK_NOTES.md). The numbers (B5, C11, ...) are the ones used there and in commits. An item is deleted
in the commit that finishes it, and what was done goes to `CHANGELOG.md` or `FORK_NOTES.md`.

## Before the first release

- [ ] **B14** First install over adb on a fresh Invoke, start to finish without a workaround. It ran through once, but the
  speaker's address changed on the way and the final check looked at the old one; repeat with the fixes.
- [ ] **B19** Confirm on a speaker and a router where the address changed that it now stays the same over restarts (the
  name request without client ID, `dhcp_name` in `targets/invoke/target.sh`).
- [ ] **T1** On a new speaker: Erase all settings by the reset button and from the web page (afterwards the setup
  network is back and Afterparty still installed), set it up again, everyday use, two speakers hearing one wake word.
- [ ] **T2** On a new speaker: a good update installs, a badly signed one is refused, one that never starts is rolled
  back; the switch from the original project; `uninstall.sh`.
- [ ] **T3** `build.sh` from a fresh clone in one go. Every part except Tidal has been built from a fresh clone, one script
  at a time, with rootless podman; open: `build.sh` start to finish, and the same with Docker.
- [ ] **B10** Release signing with keys that cannot be copied from a computer, more than one accepted key, and written
  steps for replacing a lost one.
- [ ] **B11** Reproducible packages: two builds of a version give the same file.
- [ ] **D1** Flashing mode: find out when exactly to press mic-off four times (`docs/INVOKE.md` says how to tell whether
  it worked, not the timing). Better still, only once: the vendor's ramdisk has a script that restarts the speaker into
  USB mode without buttons (`reboot_usb.sh`); try it between backup and flash.
- [ ] **D3** Describe the way into flashing mode without buttons (from the backup ramdisk) once it has worked on a second
  speaker; it did on the first.

## Installing and setup

- [ ] **I1** Installing Afterparty must not need Docker or podman. Today a fresh clone builds everything itself, which
  needs Docker and Go, because there is no published release for `--prebuilt`; `--prebuilt` and `--package` do without
  Docker but still need Go to check the signature. Possible way, not decided: publish signed releases and make the
  package the normal path, and check the signature without Go. Building from source may keep needing containers.
- [ ] **I2** (high priority) Setup over Bluetooth Low Energy (Improv, from Home Assistant or a phone) instead of the vendor's
  setup network: Wi-Fi details without the computer leaving its own network, the speaker's current address reported back,
  progress and clear errors such as a wrong password. The Wi-Fi password must not cross an unprotected link. First find
  out whether the kernel and chip can advertise and accept a connection, and whether Afterparty runs before there is
  Wi-Fi; then a design, then code. For a first install it only helps if Afterparty is on the speaker before it joins
  Wi-Fi: check whether it can be written to `/data` (yaffs2) over USB from the backup ramdisk, which would also remove the
  time with an open adb port. If none of this works, the setup network stays.
- [ ] **I4** (high priority, before v1.1.0) Home Assistant finds the speaker by itself and adds it like any ESPHome device:
  *Discovered*, *Add*, done. No address, encryption key or access token to type. Today the port and the announcement stay
  off until an allowed address is entered, and only a client that already has the key can connect. Home Assistant can
  hand a new device its key when it is added (`noise_encryption_set_key`); the speaker has to support that, and once it
  has a key only that key counts. Speakers that are already connected must stay connected.
- [ ] **I3** Choose the room after Home Assistant is connected, from a dropdown of its real areas, not by typing it
  beforehand. The first run asks for the name only; without Home Assistant there is no room question unless something
  else uses it; if the areas cannot be loaded, say why instead of falling back to a text field. To find out for the
  design: Home Assistant may use the suggested area only when it first creates the device, so choosing in Home Assistant
  and reading it back may be the better way; and whether the areas can be had without a long-lived token.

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
