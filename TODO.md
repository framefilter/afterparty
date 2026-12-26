# To do

The one list of open work on Afterparty. New items go here, nowhere else; background and decisions are in
[FORK_NOTES.md](FORK_NOTES.md). The numbers (B5, C11, ...) are the ones used there and in commits. An item is deleted
in the commit that finishes it, and what was done goes to `CHANGELOG.md` or `FORK_NOTES.md`.

## Before the first release

- [ ] **B14** First install over adb on a fresh Invoke, start to finish without a workaround.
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
- [ ] **D2** The README asks for 2.4 GHz Wi-Fi. A speaker was set up with a 5 GHz network; check which band it uses and
  correct the README and `docs/INVOKE.md`.
- [ ] **D3** Describe the way into flashing mode without buttons (from the backup ramdisk) once it has worked on a second
  speaker; it did on the first.

## Installing and setup

- [ ] **I1** Installing Afterparty must not need Docker or podman. Today a fresh clone builds everything itself, which
  needs Docker and Go, because there is no published release for `--prebuilt`; `--prebuilt` and `--package` do without
  Docker but still need Go to check the signature. Possible way, not decided: publish signed releases and make the
  package the normal path, and check the signature without Go. Building from source may keep needing containers.
- [ ] **I2** Wi-Fi setup from Home Assistant or a phone over Bluetooth Low Energy (Improv) instead of the vendor's setup
  network. First find out whether the speaker's kernel and chip can advertise and accept a connection, and whether
  Afterparty runs before there is Wi-Fi. If so, a design comes before any code; if not, the setup network stays.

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
