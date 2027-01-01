# Afterparty: notes on this fork

Afterparty started from Leuchtfeuer v1.0.4 by shrippen (see "Where this comes from" in the README). This file records
what Afterparty does differently and why. Its history starts at the original's tag `v1.0.4`. The earlier rounds were built
and tested on a development machine; since then the releases run on one Invoke with Home Assistant. Items marked
*device* were open at the time of their round; their checklists say what was checked on the speaker.

## What changed and why

| Commit | Change |
|---|---|
| Check every media URL before it reaches GStreamer | New module `src/mediaurl`: one strict check (http/https only, host required, no whitespace, quotes, backslashes, control or line-separator characters, at most 4096 bytes). Used by the Cast receiver (LOAD answers `LOAD_FAILED`) and by every daemon path that plays a URL: stations, radio search, alarms, announcements, `PlayStream`, and a final gate in the player itself (podcast enclosures and HA text-to-speech URLs were unchecked). |
| Make the Cast receiver opt-in | `SERVICE_CAST="off"` by default for new installs. An existing config keeps its value: **turn Cast off by hand on the installed speaker** unless it is needed. |
| Restrict the voice port to Home Assistant | New setting *Allowed address* (`voice.allow`, IPs, comma separated); voice stays off until it is set. Connections from other addresses are closed; a second client cannot take over a running session (it may only ask for the device description); the ring shows a blue LED on top of any scene while the microphone streams. |
| Pin the speaker's certificate in the integration | https only (http entries get a repair issue and stop loading); the speaker's certificate fingerprint is stored in the config entry at setup (trust on first use) and every request checks it; a changed certificate starts re-authentication, which shows the new fingerprint and pins it only after confirmation. Discovery never changes the stored address: a different advertised address raises a repair issue instead. New *Reconfigure* flow to change the address on purpose. The speaker shows its own fingerprint under System > HTTPS. Let's Encrypt certificates are checked against the CA store instead of pinned (they rotate). |
| Require a browser login for credentials and updates | The API key (used by the integration) can no longer read or change HA, MQTT, voice or update settings, run the HA connection test, upload or roll back updates. Peer copy no longer copies HA and MQTT settings. The HA test uses the stored token only for the stored address. Docs recommend a dedicated non-admin HA user. |
| Keep stored secrets only on the same connection | The stored MQTT password is kept only when host, port, user, TLS and certificate check are unchanged; the HA token only for the identical URL (scheme included). Any change, including a downgrade (TLS off, certificate check off, https → http), clears it. |
| Sign version and target with the checksum | Release manifest v2 signs version, target and SHA-256 together (`src/relsign/release`). The speaker refuses older or equal versions and other targets and checks the unpacked `VERSION`. `install.sh --prebuilt` always verifies the signature (`scripts/verify-release.sh`) and stops without key or Go. `tools/make-release.sh` refuses dirty or untagged versions. The upstream public key was removed from `docs/release-key.pub`. |
| Close adb at boot and keep it closed | After installation, adbd is stopped in `boot.sh` before the hook, first in `target_init`, and on every pass; it is never started again, even when the own dropbear fails (the vendor sshd is restarted instead). |
| Add an optional AirPlay password | `AIRPLAY_PASSWORD` in the config (empty = open, as before). |
| Replace secret files instead of rewriting them | The AirPlay config is written to a new 0600 file and moved into place; the daemon writes settings, config, API keys, sessions, sealed secrets and the TLS key the same way, so a leftover readable file never keeps its permissions. |
| Verify every build download | Checksums for the downloaded archives that had none (dropbear, ffmpeg, Tidal certificate); clones by tag compare HEAD with that tag's commit. Only versions the scripts already named are checked; nothing new is pinned. |
| Pin external base images by digest (**optional, separate commit**) | Base images referenced by digest instead of tag. This changes what gets built over time, so it is the user's choice: revert this one commit to follow the tags again (tests still pass). |
| Redesign the web interface | Own small design system (`web/app.css`, `docs/web-ui-design.md`) instead of the vendored Kante kit and its fonts: grouped navigation (sidebar, phone bottom bar with menu sheet), a home page with the volume as the light ring and one row of connection tiles, confirm dialog for destructive actions, advanced settings folded, light and dark theme. Web assets 1.81 MB → ~0.25 MB raw. Pre-login paths: `/kante/*` gone, `/boot.js` added. Service scripts name their title in English too (`# title-en:`, sent as `titleEn`); btagent writes the pairing window length into its state (`window`, seconds), so the button shows the real duration. The original's rule to build every interface from Kante does not apply to this fork; `docs/web-ui-design.md` is its own spec. |
| Simplify the web interface | Six sections (Home, Listen, Speaker, Home Assistant, Network, System) with anchored parts instead of 15 pages; old `#/…` routes redirect to the same part. Explanations moved behind `?` buttons that open a native popover (no script fallback; without `popover` the text shows inline). The Home Assistant section follows the connection mode: with ESPHome, what does not apply there (API keys, MQTT, Wyoming port, listening mode, wake-word slots) sits in one "Other ways to connect" disclosure, and an ESPHome API that is not running shows as a warning with its reason. A first-run card on Home (password, connection, name and room) replaces the setup page. Services moved from Home to System; Home keeps a "Problems" tile. A calm notice for browsers that lack what the page needs. `GET /api/settings` reports `homeAssistant.tokenSet` (never the token), and the page asks for Home Assistant entity lists only when address and token are stored (before, it got a 400 and the browser logged an error). Tests: control and help-text inventory against the old UI, routes and mode hiding, real browser engines (`tests/browsers/run.sh`). Web assets stay within the size budget. |

## Tested here vs. needs the device

Tested on the development machine (`sh tests/run.sh`): Go unit tests of all
modules (URL check, Cast LOAD refusal, voice allow-list/takeover/mic LED logic, secret retention, release
signatures and version order, file modes), the Home Assistant integration against a real local TLS server
(pinning, mismatch → re-authentication, zeroconf, reconfigure, http refusal), shell tests for the boot hook, adb,
AirPlay config and build-script checks, structure check.

*Device* (not run anywhere yet):

- Playback of real stations, podcasts, HLS, Cast and TTS still works with the stricter URL check (an unusual URL
  with spaces or quotes is now refused; encoded `%20` is fine).
- Voice with *Allowed address* set to Home Assistant's IP: wake word, streaming, the blue LED while listening.
  If HA reaches the speaker through NAT/another address, that address must be entered instead.
- adbd really stops at boot (`/system/bin/stop adbd` from `boot.sh`) and stays off after a reboot and after a
  failing dropbear; SSH and the web interface still work.
- shairport-sync 5.6.3 accepts `password = "..."` and iOS asks for it.
- Integration: set up against the speaker with HTTPS on; the fingerprint shown in HA matches System > HTTPS.
- A signed web update from the fork's own release, and refusal of an older one.

## Deliberately not done

- **Replacing `gst-launch` with a programmatic pipeline.** Needs a cgo/C helper against the speaker's GStreamer 1.10
  (cross-compiled, tested on the device) or piping via `fdsrc`, which breaks HLS and ICY titles. The strict URL
  check keeps the URL one token for gst-launch's lexer (checked against the 1.10 parser source); a real pipeline
  remains the better long-term fix.
- **Dropping root for media services.** Services share ALSA devices, `/run` sockets, the LED and the vendor's
  init; doing it blind risks a silent or unbootable speaker. Needs device work: one service at a time (start with
  librespot and shairport), check device-node permissions, `/data/afterparty` ownership.
- **Removing Tidal / OpenSSL 1.0.2.** Tidal Connect is a separate, off-by-default service and the user may want
  it; removing it is a product decision. Leaving it off is the mitigation.
- **Voice transcripts in HA history, open Bluetooth pairing window**: Home Assistant settings / product choices,
  not code bugs.
- **librespot credential cache** (`/data/afterparty/librespot-cache`) is written by librespot itself. Checked on the
  speaker: the files are 0644 and the cache directory 0755, inside `/data/afterparty`, which is 0700 root. So only
  root reaches them, through the parent directory, not through their own permissions.

## Open questions

1. **Pin or follow updates**: decided for the Go toolchain, GitHub Actions and base images (pinned, in `tools/pins`;
   section "Version pins"). Still open for the other rows of that section.
2. **Release signing.** Decided: offline only. CI never signs (section "No signing in CI"); the
   public key is `docs/release-key.pub`.
3. **Update source.** The search for new versions is on by default (`UPDATE_CHECK="off"` stops it) and looks at this
   project's own releases: the signed `manifest.json` of the channel. Test versions go to the beta channel
   (`tools/publish-beta.sh`). Without a choice in Home Assistant ("Update channel") a test version follows beta and a
   finished one stable.
4. **Cast**: keep it at all? It is the largest unauthenticated surface even with the URL check (TODO.md, Q1).
5. **Tidal**: decided, it stays. The installer asks for it when building from source (default no); once installed, the
   web interface switches it on and off. Release packages never contain it (proprietary, no license to pass it on).
6. **Sendspin volume**: one volume. Music Assistant's volume and mute are the speaker's own,
   the same value as the knob and Home Assistant; section "Sendspin volume is the speaker's volume". `SENDSPIN_VOLUME="own"`
   brings back upstream's separate software volume in the player.
7. **Voice entities**: settled by removing the integration and Wyoming (section "Regional cleanup and ESPHome only");
   the ESPHome device has the voice assistant entity Home Assistant provides itself.

## Before going public (what was done)

Open items, this list's and all others, are in [TODO.md](TODO.md). Done so far:

- [x] **B1** Upstream addresses in docs, `install.sh`, the update check, the integration manifest and CI: switch all
  in one commit once the fork has an address; `fork_identity_test.sh` then fails on an upstream address outside the
  thanks and the history; the Gitea steps go. *Done: section "Project address".*
- [x] **B2** Project page `docs/index.html`: Afterparty heading, footer with thanks and "fork of", upstream history
  under its own heading, absolute `og:image`. *Done; the page also no longer promises HDMI or USB output, which the
  Invoke does not have.*
- [x] **B3** Release check off by default until the fork's channel exists, then pointed at it. *Off by default since
  release 8 (only `UPDATE_CHECK="on"` asks); it points at the fork's releases since B1.*
- [x] **B4** A file-by-file sweep before publishing: every tracked file got a verdict; the original's agent rules,
  review guide and audit, its shared demo data and stale notes went (section "Sweep before publishing").
- [x] **B6** Update: roll back when the new hook never reaches its loop (`restart_all` waits for a fresh heartbeat
  and a daemon pid; `boot.sh` rolls back on a stale `update-pending`). *Done: section "Update whose hook never
  starts".*
- [x] **B12** `WEB_UI="off"`: no listener, firewall port closed (release 8: no web port, no announcement in the
  network, no HTTPS start; the hook leaves 80/443 closed; tests `TestWebUIOffSwitch`, `hook_test.sh`).
- [x] **B13** "Known limits" and the switch from the original project in the README. *Both done. `HOMEASSISTANT.md` is
  gone with the integration; the README's "Connect to Home Assistant" covers ESPHome.*
- [x] **B15** HACS and MQTT: obsolete, both removed (section "Regional cleanup and ESPHome only").
- [x] **B16** Transition code: only what served our own way back is removed; the move from upstream Leuchtfeuer
  stays and is tested (release 6; section "Renamed to Afterparty").
- [x] **B17** `config.example`: `SERVICE_TIDAL`. *Stays "on": the switch does nothing unless Tidal was chosen in the
  installer, and whoever chose it expects it to work.*
- **B7** (part): own tones, replaced sounds, wake words and a restored backup leave the 8 MB reserve of `/data` free, so
  settings and state still have room (`checkDataReserve`, test `TestUploadsKeepDataReserve`; release 8).
- **B5** and the rest of **B8** (2026-12-30): `nightBlocked` (update_night.go) keeps night installs away from timers and
  from alarms due within 30 minutes, asked again right before applying (`errPostponed`: the night is not used up). REL-12:
  the second line of `update-pending` names the services that were off, not installed or failing before; `update_watch` leaves them
  out. Cost if wrong: a new version that breaks a service which was failing before is not taken back; afterpartyd itself
  always counts. REL-13: `applyEnded`. REL-18: `disable-hook` at the start closes the watchdog too. REL-11 and REL-17 were
  already done (keeper.go; uptime instead of the clock), as was trimming logs sooner (keeper looks every 10 s).
- **B8** (part): REL-16, an alarm in the skipped hour of the summer-time change rings at the first minute after it
  (`alarmAt`: ringing, next alarm and the make-up after a restart agree; test `TestAlarmInSkippedHourRingsAfterIt`;
  release 8).

## CI

Designed December 2026 after CI kept failing on GitHub for reasons the local run never saw (a missing Python module,
no `aplay`, SIGPIPE ignored, shellcheck present only on the runner) and the sendspin-cli workflow took 43 minutes to
fail. The cause was the same each time: the environment was assembled differently in each place, and the suite
skipped whatever was missing.

- **One environment.** `tools/docker/ci.Dockerfile` holds every tool `tests/run.sh` needs at pinned versions (Go from
  the `golang` image of the `go` pin, Node, distribution packages from a fixed snapshot date, Python venvs from hash-locked
  files in `tools/ci/`, all Go modules). `tools/ci-image.sh` is the only place that builds and runs it. CI builds the
  image from the repository when its inputs change and keeps it as a file in the Actions cache (key: hash of the
  Dockerfile, the locks and every `go.mod`/`go.sum`); it is in no registry (GitHub Packages shares the 500 MB of a free
  private repository with artifacts) and never built by hand. Cold build: about 1.5 minutes locally, see the run
  times for GitHub. The cache drops entries not used for 7 days; the weekly maintenance run loads it, so a quiet week
  costs nothing, and a lost entry only means one rebuild.
- **Same run locally.** `tools/ci-local.sh` runs exactly the CI jobs in the same image. The sources go into the
  container as a tar (tracked and new, not ignored files; `--committed` for HEAD only), without bind mounts and
  without network, as a non-root user: the same under rootful Docker on a runner and rootless podman. Inside the image
  `AFTERPARTY_CI=1` makes every "übersprungen" (skipped) step a failure; only the browser test (Playwright, about 1 GB
  of browsers, not in the image) may skip.
- **Jobs** (`ci.yml`, push to `main` and `ci/**`, pull requests, by hand): `image` (cache lookup, build on a miss),
  then `suite` in three parallel groups, `checks`, `go`, `scripts` (the groups of `tests/run.sh`; a test keeps the
  matrix equal to them). A failed step shows as an annotation on the run and in the list at the end of its job, with
  its name. `sendspin-cpp.yml` runs only when sendspin-cli's inputs change (pushes to `main` and pull requests):
  `build` and `test` (unit tests under qemu) in parallel, then `reproducible` (both machines built the same file).
  `release.yml` runs `suite`, `sendspin` and the package build in parallel; the draft waits for all three.
  Expected: about 5–6 minutes from push to result; about 12 billed minutes per push (each job is rounded up to a
  minute), plus about 12 when sendspin-cli's inputs change.
- **Prebuilt cross gcc.** sendspin-cli needs a cross gcc 14 for the Invoke's glibc 2.23; building it takes about
  25 minutes on a 2-CPU runner, so CI never builds it. `tools/toolchain-publish.sh` builds it once from the pinned,
  checksummed sources (`tools/build-cross-gcc.sh`), packs it byte for byte reproducibly (sorted, times and owners
  zeroed, `ar` in deterministic mode; two builds give the same file) and attaches it as `cross-gcc-<key>.tar.zst`
  (about 80 MB) to the prerelease `toolchain-<key>` of this repository. Never "Latest" (the stable update channel
  reads `releases/latest`), never replaced. The key is `tools/ci-sendspin.sh toolchain-key` (its tool lines, its
  build script and its two Dockerfiles). The line `prebuilt cross-gcc <key> <sha256>` in `tools/sendspin-cpp.versions`
  is the only thing trusted: `tools/ci-sendspin.sh toolchain-fetch` downloads with the run's read-only token and
  unpacks only on that SHA-256 and a matching stamp. A changed input without a new line fails the `checks` group
  (`toolchain-check`) with what to do. `tools/toolchain-publish.sh --verify` rebuilds it and compares it with the
  published file. Locally `tools/ci-local.sh sendspin` fetches it the same way (with `AFTERPARTY_REPO=<owner>/<name>`;
  `CI_LOCAL_TOOLCHAIN=build` builds it instead).
- **A release trusts no cache.** Actions cache entries can be written by other runs, so every workflow on the
  release path gets `fresh: true` (every cache step off) and `setup-go` runs without its cache. The cross gcc is the
  prebuilt one, checked against the SHA-256 in the repository. The CI image (about 700 MB packed) does not fit the
  free plan's 500 MB artifact storage and is not worth publishing (it changes with every Go module update; a cache
  miss costs about 4.5 minutes), so in fresh mode one job builds it and runs all three groups.
  `tests/workflows_test.sh` fails if a cache step reaches the release path, an artifact comes from another run, a
  workflow builds the cross gcc, or a job builds sendspin-cli or the packages without fetching it checked.
  Jobs behind a job that can be skipped carry an explicit `if:` on their predecessors' results, so `reproducible` and
  the draft cannot be skipped silently (also checked by the test). `fresh` can be started by hand (workflow_dispatch)
  to rehearse a release run.
- **Rootful Docker.** Files a build container writes into a mounted directory belong to root on a runner, and the
  host script could no longer write next to them (`build/sendspin-cpp/tests/flags-cli.txt: Permission denied`,
  hidden locally because rootless podman maps root to the user). `drun` in `tools/docker-run.sh` hands such files back
  to the caller after each run (`tests/drun_test.sh`).
- **Security.** Releases use no cache (above). Every workflow declares `permissions` (read only, except the draft release, the weekly issue and the
  sendspin-cpp bump), no `pull_request_target` or `workflow_run`, no secret in ordinary CI, every action pinned by
  commit SHA, every checkout without a stored token, a timeout on every job, and the signing key never in GitHub
  (RELEASE.md). `tests/workflows_test.sh` checks all of it.
- **Release cost.** About 37 billed minutes: `suite` in one job (about 13), sendspin `build`/`test`/`reproducible`
  (about 12), the package build (about 10), the draft (1); about 15 minutes from tag to draft. A new cross gcc
  (rare, by hand) costs no Actions minutes: about 4 minutes on a desktop machine. Stripping only the compiler's own
  programs leaves sendspin-cli byte for byte the same (checked against an unstripped build).
- **Open: first release.** Confirm on the release run that `reproducible` ran and passed in fresh mode (the job
  conditions and the test are in place, but a fresh run has not run on GitHub yet).
- **Dropped.** The original's `.gitea/` workflows (a PR reviewer for its Gitea, inert on GitHub); push CI on other
  branches (open a pull request or start CI by hand); the `setup-go`/`setup-node`/`setup-python` steps.

## Version pins

Since December 2026 the Go toolchain, GitHub Actions (by commit SHA) and the base images (by
digest) are pinned, each in one place: `tools/pins`, together with the package snapshot date of the CI image.
`sh tools/pins.sh apply` writes them into every `src/*/go.mod`, every workflow in `.github/workflows` and every
Dockerfile in `tools/docker`; `tests/workflows_test.sh` runs `sh tools/pins.sh check`, which fails on any place that
differs, on any action or image without a line in `tools/pins`, on a `FROM` without a digest and when the
`golang:<version>` image of the CI differs from the `go` line.

**Nobody has to look for updates by hand.** Every Monday `.github/workflows/maintenance.yml` runs
`tools/pin-check.py`: it compares each line of `tools/pins` (Go, actions, image tags and digests, the snapshot age),
the cross-gcc tool lines of `tools/sendspin-cpp.versions` and the Python pins in `tools/ci/requirements-*.in` with
upstream, and keeps one issue, "Pins behind upstream", with a checklist of what is behind (closed again when all
is current). Dependabot (`.github/dependabot.yml`) opens one grouped pull request a week for the Go modules
(`go.mod`/`go.sum` are their own source). It is not used for actions, images or Python: it would edit the copies
instead of `tools/pins`, or bump single packages inside a resolved lock. sendspin-cpp has its own weekly check
(`sendspin-cpp-update.yml`). Cost: about 2 billed minutes a week (pin check, keeping the image cache warm).

**How a bump flows:** a branch with the change (below), a pull request, CI runs on it (a changed image input
rebuilds the CI image in that run; a changed cross-gcc input needs a new prebuilt toolchain first, below), merge
when green; the next weekly run ticks it off the issue. To bump one:

- **Go**: pick the newest 1.26.x from https://go.dev/dl/, change the `go` line, `sh tools/pins.sh apply`, then run
  the Go tests (`sh tests/run.sh`). CI takes the version from `src/afterpartyd/go.mod`. The `go` lines in go.mod
  (language version) stay as they are.
- **An action**: look up the release on the action's GitHub page, take the full commit SHA of its tag
  (`git ls-remote https://github.com/actions/checkout refs/tags/v4.4.0`; for an annotated tag the line ending in `^{}`),
  change the `action` line (name, SHA, tag), `sh tools/pins.sh apply`. A new action in a workflow needs its own line
  first.
- **A base image**: `podman pull <name:tag>` and `podman image inspect --format '{{index .RepoDigests 0}}' <name:tag>`
  give the digest; change the `image` line (a new tag is fine: `apply` finds the image by its name),
  `sh tools/pins.sh apply`, rebuild the images that use it. For the CI image (`golang`, `node`, `uv`) CI does that
  itself; locally `tools/ci-local.sh`. The Go version and the `golang:<version>` line change together.
- **Distribution packages of the CI image**: change the `snapshot apt` line to a newer time stamp
  (`YYYYMMDDT000000Z`, any day the snapshot archive of the base image's distribution serves; the Dockerfile names it),
  `sh tools/pins.sh apply`. If that archive is down, the image build stops with a message naming it; nothing falls
  back to the moving package sources.
- **Python in the CI image** (Home Assistant test package, aioesphomeapi, lizard): change the version in
  `tools/ci/requirements-<name>.in`, run `tools/ci/lock.sh <name>` (resolves all dependencies with hashes for the
  image's Python), commit both files. lizard must match the `dependencies` line of `tools/structure-check.py`.
  The local venvs of `tests/homeassistant/run.sh` and `tests/esphome/run.sh` install the same lock files.
- **Cross-gcc tools** (binutils, gcc, gmp, mpfr, mpc, cmake): version and SHA-256 in `tools/sendspin-cpp.versions`
  (section *sendspin-cpp-cli: build and versions*). For binutils, gcc, gmp, mpfr and mpc (and for changes to
  `tools/build-cross-gcc.sh` or its Dockerfiles) the prebuilt cross gcc follows: commit the change on the branch,
  `tools/toolchain-publish.sh --upload` (builds it fresh, about 4 minutes, creates the prerelease `toolchain-<key>`
  and prints the new `prebuilt cross-gcc` line), put that line into `tools/sendspin-cpp.versions`, commit, push; CI
  then builds and tests sendspin-cli with it. Until the line is there the `checks` group fails and names the step.
  Old `toolchain-*` prereleases stay (older commits refer to them); delete one only when nothing needs it any more.

The rows below that are not pinned by `tools/pins` stay as described until you decide.

| Dependency | Now | Pinning would change | Trade-off |
|---|---|---|---|
| Base image `muslcc/x86_64:armv7l-linux-musleabihf` (dropbear, librespot toolchain) | Pinned by digest (`tools/pins`) | Same toolchain on every build | Reproducible and safe against a swapped image, but no fixes until the digest is updated by hand |
| Base image `alpine:3.24` (+ `apk add` packages) | Pinned by digest (`tools/pins`). `apk add` always follows the 3.24 repo | Frozen base; packages still follow the repo | As above; fully freezing apk packages would need version pins per package |
| Base image `rust:1-bookworm` (+ `rustup target add`) | Pinned by digest (`tools/pins`) (follows Rust 1.x) | Fixed Rust version | Rust updates can break or fix the librespot build; `--locked` keeps the crates fixed either way |
| Base image `ubuntu:16.04` (+ `apt-get install` cross toolchain) | Pinned by digest (`tools/pins`). Xenial is end of life, so it hardly changes | Little in practice | Pin costs nothing here; mainly protects against a swapped image |
| `alac` (Apple ALAC decoder for shairport-sync) | Fixed to one commit (`tools/build-shairport.sh`), recorded in `alac.commit` | Following HEAD | Upstream has no tags; new commits are checked by hand before the pin moves |
| Tidal bundle `.deb` packages (Debian archive, incl. OpenSSL 1.0.2) | Whatever the archive serves; checksums recorded in `SHA256SUMS` after download | Compare against known checksums | Old archive rarely changes; pinning would stop a swapped package |
| Already named by upstream (dropbear, librespot, sendspin, shairport-sync, snapcast, bluez-alsa, fdk-aac, pupnp, gmrender, BlueZ, mbedTLS, curl, FLAC, alsa-lib, OpenSSL, opus, Go, ffmpeg, Tidal binary) | Fixed versions; the fork only added integrity checks (checksum or tag-commit comparison) | Nothing | Updating one means changing version and checksum/commit together |
| sendspin-cli (sendspin-cpp-cli) with sendspin-cpp and its libraries, gcc/binutils/cmake for its build | **Not decided.** `tools/sendspin-cpp.versions` holds every tag with its commit and every tool archive with its checksum; see *sendspin-cpp-cli: build and versions* | Option A: stay on the recorded release until someone bumps it | Option A is reproducible and every update is a deliberate step; option B (bump to the newest release before each release) gets fixes sooner but can break the build on a new upstream release, which then stops the build until the patches are updated |
| Go modules, Rust crates | Fixed by `go.sum` / `Cargo.lock --locked` | Nothing | Unchanged from upstream |

## Second round: interface, language, Sendspin, voice

| Commit | Change |
|---|---|
| Redraw only what changed in the web interface | The status arrives on every change, every 10 s and every second while a timer runs; the overview rebuilt the whole page on any change, other pages rewrote their live parts every time, and each rewrite made the card layout take every card out and put it back (focus, open help, scroll and half-pressed buttons were lost). Now each part is written only when its content changed (`web/live.js`), cards are redistributed only when cards come or go, the countdown rewrites only the timer list. Measured with the demo build in a browser: removed elements in 12 s with timers running went from 264 to 26 (overview; the remaining ones are the countdown rows) and from 117/78 to 0 (Home Assistant/network pages). |
| Send English and German error messages; Merge English messages | The interface was already bilingual (English default, German via the switch); the daemon's messages were German only. All user-facing errors and status texts now carry an English version (`errorEn`, `…En` fields; `TestMessagesTranslated` keeps it that way), the interface picks by language. |
| Translate the integration's error messages | Home Assistant exception translations (English/German) for unknown station, announcement without url/tone, https-only, failed commands; the speaker's error text in Home Assistant's language. |
| Print command-line errors in both languages | `-set-password` errors show both versions. |
| Release Sendspin's audio device when idle | See the Sendspin review below. |
| Ring voice timers, set the mic, let HA reconnect | See the voice review below. |
| Set the microphone state from Home Assistant | The integration's mic switch sets the state (`POST /api/voice/mute`) instead of toggling, so it cannot end up inverted; older speakers still get the toggle. |

### Sendspin review (sendspin-go 1.8.2, read against its source; removed in January 2027)

- **Fixed: Sendspin counted as playing forever after the first song.** sendspin-go kept the ALSA device open after
  `stream/end` and across reconnects; Afterparty detects Sendspin by the open device. Effects: "Now playing" and
  Home Assistant showed Sendspin all the time, and once another source or the sleep timer had muted it, it never got
  its next start and stayed silent until the service restarted. Patch `tools/patches/sendspin-release-output.patch`
  (applied by `tools/build-sendspin.sh`, tested against v1.8.2 on the development machine, including `-race`).
- **Reconnect:** sendspin-go reconnects by itself (0.5 s doubling to at most 30 s, no limit); a dead link is noticed
  through ping/pong (read deadline). With `SENDSPIN_SERVER` set it retries that address; without it, it searches
  again by mDNS (5 s per try). If the process exits, the hook restarts it within 30 s.
- **Volume:** Music Assistant's volume is applied inside sendspin-go (software gain), independent of the speaker's
  own volume, and turning the knob is not reported to Music Assistant. Mapping it to the speaker's volume (as AirPlay
  does) would need a hook in sendspin-go: a decision, not done.
- **Sync:** sendspin-go buffers 150 ms and has `--static-delay-ms` (0–5000, kept in its own `player.yaml` under
  `/data/afterparty/sendspin`); the latency of the speaker's audio chain is unknown without measuring. Not changed.
- **Source switching / stop:** works through the source rule (others muted while Sendspin plays, back 5 s after it
  ends), now with a real end. Stop all stops Afterparty's own playback only (by design); Sendspin is stopped from
  Music Assistant.

### Voice path review (wake word, Wyoming, Home Assistant)

Likely reasons voice does nothing now, with the evidence:

1. **The microphone is muted on the speaker** (muted during testing; the integration's `voice_microphone`
   switch shows it). Muted, the speaker sends no audio, so `last_heard` stays unknown and the satellite idle.
2. **After installing this fork, voice stays off until *Allowed address* (Home Assistant's IP) is set.**
3. **Home Assistant must detect the wake word:** the speaker reports no local wake words (`info` → `wake: []`) and
   streams audio continuously; the Assist pipeline chosen on the satellite needs a wake word engine (openWakeWord).
   Without one, the pipeline ends with an error at once.
4. **Home Assistant's own Wyoming *Mute* switch** pauses the satellite (`pause-satellite`): with it on, nothing streams,
   whatever the speaker's switch says. There are two mute switches for two layers (speaker mic, Home Assistant).
5. **Microphone device and echo:** `Voice.Mic` must name the right capture device (check with `scripts/smoke.sh`);
   there is no echo cancellation, so with loud music the wake word is heard poorly (music is lowered only after
   detection).

Fixed in code: voice timers now ring (they were confirmed by Home Assistant and then silent); the mic switch sets a
state; Home Assistant's reconnect after an unclean drop is accepted from the same address instead of being refused
for up to two minutes. Protocol handling otherwise checked and fine: describe/info, run-satellite → run-pipeline from
`wake` with `restart_on_end`, ping/pong, 16 kHz/16 bit/mono chunks of 64 ms with timestamps, silence while the answer
plays, `played` after the answer, 2-minute read and 5-second write deadlines.

Duplicated entities: the integration's `voice_assistant` sensor repeats `assist_satellite.*`'s state, and its mic
switch sits next to Home Assistant's Wyoming mute switch (different layers). `last_heard` stores what was said in
Home Assistant's history. Left as they are: see decisions.

### Device test checklist (second round)

- Web interface on a phone and a desktop: with a timer running, the page does not jump, focus stays, buttons react.
- English browser → English interface; German via the switch; error toasts in the chosen language.
- Sendspin: play from Music Assistant → "Now playing" shows Sendspin; stop/pause → it disappears within ~2 s;
  start Spotify while Sendspin plays → Sendspin muted; stop Spotify → Sendspin back after 5 s; sleep timer ends →
  Sendspin silent; play again from Music Assistant → audible.
- Sendspin reconnect: pull the network for a minute, restart Music Assistant → the player comes back by itself
  (log: "Reconnect: connected"); Wi-Fi drop during playback → resumes.
- Sendspin sync in a group with another Sendspin player: measure the offset; if needed, try `--static-delay-ms`.
- Sendspin CPU use while idle after playback is ~0 (device released).
- Voice: set *Allowed address*, unmute; Home Assistant pipeline with openWakeWord; say the wake word with and without
  music; check the blue LED while listening, ducking, the answer, and that `last_heard` updates.
- Voice timer: "set a timer for 1 minute" → it appears in the interface and rings; "cancel the timer" → gone;
  "turn off the light in 1 minute" → no ringing.
- Restart Home Assistant (and pull its network cable) → the satellite reconnects within seconds.
- Integration mic switch on/off several times quickly → the speaker ends in the switch's state.

## Third round: firmware fixes from the running speaker

Each fix is one commit; the commit body names the test that failed before it.

### Root causes

- **Wi-Fi guard acted on healthy links.** It judged the link by pinging the gateway; many routers drop ICMP, so it
  saw a "dead" link every minute and roamed/reassociated (on one speaker about 1,260 reassociations in a few days).
  Each one cut streaming, the interface and the voice link. Now it judges the radio link (signal, failed
  transmissions, missed beacons, ARP to the router); a failing probe on a good link pauses the probe instead
  (`wifi_judge.go`).
- **Sendspin dropouts and growing memory.** sendspin-go's mDNS browse never stopped after connecting and leaked a
  goroutine per browse round; the dropouts lined up with the guard's reassociations above. Patch
  `tools/patches/sendspin-discovery-stop.patch` stops the browse once connected (or when a server is set).
- **SENDSPIN_SERVER not saved.** Saving another part of the device page sent the old device fields with it and
  overwrote the new value. A save now keeps fields it does not send; failed saves are reported and the
  input stays.
- **Time zone not applied.** The setting was stored, but the system link (`/data/localtime`) kept the old zone, so
  logs, alarms and the clock disagreed. The daemon now sets the link at start and on every change (`systz.go`).
- **Interface reloaded on short outages.** A 401 from anything but the speaker (a portal while Wi-Fi drops) reloaded
  the page and dropped input; stalled streams hung for minutes. Now only the speaker's own 401 counts, the header
  shows "reconnecting", stalled streams are replaced and polls time out.
- **Microphone held for days.** When capture stopped, `arecord` stayed blocked writing to a pipe nobody read; it is
  now killed with its process group.
- **Log noise.** The vendor libasound prints a dmix/dsnoop trace twice a second; `alsa-quiet` and the daemon's
  capture filter drop exactly those lines.
- **Ring and voice used ~10 % of a core while idle.** Two light-ring scenes and the voice loop copied all settings
  through JSON 25 times a second.

### Wake word on the speaker

The speaker now detects the wake word itself (mode **local**): a pure-Go port of the microWakeWord front end and
an int8 TFLite interpreter for the streaming models (`src/wakeword`, bit-exact against the reference front end, model
output within 1/256 of TFLite). Models shipped: *Hey Jarvis* and *Okay Nabu* (microWakeWord v2, Apache-2.0). No
audio leaves the speaker before detection; after it: chime, `detection`, `run-pipeline` from `asr`, audio until the
transcript. Mute stops the microphone. Measured on the speaker: detector ~3 % of one core on recorded audio; daemon
plus capture in local mode about 10 % plus 5 % of one core; no false accepts in 2 minutes of music and speech played
through its own loudspeaker. Range and real-voice accuracy need people in the room.

Home Assistant needs, in local mode: the Wyoming satellite with an Assist pipeline that has speech-to-text and
text-to-speech; **no** wake word engine. Reload the Wyoming integration once so it sees the new wake words.

Two wake words at once, or none (ESPHome link): Home Assistant shows two wake word selects, each with its own
assistant, and sends the words of both. The speaker keeps the slots in `voice.wakeWords` (at most two), runs one
detector per word on a shared front end and names the word that fired in the request, so Home Assistant picks that
slot's assistant. "No wake word" on both selects (an empty list) is a state of its own (`voice.wakeOff`): no
detection, and the microphone opens only after a button press, as in mode *button*; it survives restarts and is
reported back as no active word. A list of unknown words alone changes nothing. `voice.wakeWord` is the field older
releases read; it always names a built-in word (the first built-in slot, else the previous one), so a rollback
listens to a word it has. Known limit: an older release does not know `wakeOff`, so after a rollback a speaker set to
"No wake word" listens to that built-in word again until the setting is made once more.

Own wake words: microWakeWord v2 models uploaded in the web interface (card *Wake words*, model with its `.json` or
phrase, cutoff and window), imported by a link to the `.json` (the model is fetched from next to it, optionally with
its SHA-256), or offered by Home Assistant (below). They live in
`/data/afterparty/wake-custom/` (`user/`, `ha/`; ids `user_<name>`, `ha_<name>`), which no update writes or
removes; at most 8 models, 512 KB each, 1 MB together, and the 8 MB update reserve on `/data` stays free. Each model
is checked before use in a child process (`afterpartyd -wake-check`) with an address-space and a 10 s CPU limit,
a 15 s deadline and low priority: the description within limits (cutoff 0.01–0.995, window 1–20, phrase 1–40
printable characters, at most 8 KB), the model within the loader's limits across the whole graph, no detection on
silence, a speech clip and noise, and at most 3 ms per model step. The result (`<id>.ok`, with SHA-256 and the
daemon version) is written last, so a half installed model is never used; a changed file or a new daemon version
means a new check at start. While a model loads, `<id>.loading` stands; if the daemon dies there, the next start sets
the model aside (`<id>.crashed`) until the owner checks it again or deletes it, so one model cannot drive the speaker
into the restart brake. Built-in words can be hidden (`voice.hiddenWakeWords`), not deleted (an update would bring
them back). Equal phrases are offered once (own before Home Assistant before built-in), as in linux-voice-assistant,
because Home Assistant matches the detected phrase to pick the assistant. A slot whose word is missing, broken or
hidden is skipped; if no slot is left, the first word that is not hidden listens instead, and the card says why.
Backups include own models but never their check records; after a restore they are checked again. The card's *Test*
listens for one word for 20 s and shows its value and hits; a hit only chimes.
Wake test mode (`POST /api/voice/wake-test {"words": [...], "minutes": N, "chime": false}`, `DELETE` ends it): the
same for one or two words and 1 to 120 minutes, chime only on request. Hits are counted per word (status
`wakeTest.perWord`) and logged ("wake word test heard ..."), but never reported to Home Assistant: no detection, no
pipeline, no audio. For false-wake measurements with speech from the speaker itself (a false wake would otherwise
reach the assistant, which may switch real devices) and for owners trying their own models. It ends by itself and
is not stored, so a restart or a forgotten test cannot leave the speaker deaf. Tests
`TestWakeTestModeCountsWithoutAssistant`, `TestWakeTestModeLimits`, `TestWakeTestModeAPI` (did not compile before).

Wake word settings (measured): an own model whose cutoff is below 0.95 or whose window is below 5 gets a warning in
the card and in the upload result (`warning`, `warningDe`) with the recommended cutoff 0.97 and window 5; it stays
usable, the owner decides. Where the floor comes from: the repository's detector over 21.6 h of audio without the
wake word (LibriSpeech dev-clean speech 6.1 h, GTZAN music 8.4 h, ESC-50 sounds 3.1 h, synthetic workout-room noise
2 h, television-like and workout-room mixes 2 h) and over Piper-synthesised positives (69 voices, 3 speeds, quiet
and with noise at 20, 10 and 5 dB). Hey Jarvis and Okay Nabu had no false accept from cutoff 0.95 with window 5 on
(one each at 0.90/5, 15 and 22 at 0.60/3). A custom model from a community trainer, shipped with 0.60/3, had 7.6
false accepts per hour there, 1.3 at 0.97/5 and still 0.6 at 0.99/10: a model like that needs retraining, no
setting fixes it. Window 3 gave more false accepts than 5 at every cutoff. On synthetic speech the recall barely
changes between 0.60 and 0.99, so it says little about a real voice; the card's *Test* shows how high one's own
voice gets. Each detection is logged with the window mean at the hit and the setting ("wake word detected
(hey_jarvis, p=0.99, cutoff 0.97, window 5)"), so a false wake can be judged from the log. Tests `TestWakeHitInfo`,
`TestWakeLooseSettingWarns`, `TestDetectorHeyJarvis`, `TestDecisionLikeESPHome`.

Wake word over music: the word has to get through at full music volume (music drops only after it), and many
hits sit just above 0.97. *Wake word sensitivity* (`wakeSens`, `wakeSensitivities`) offers the levels of Home Assistant
Voice, 0.97/0.92/0.83: measured there for the same Hey Jarvis model with 0.56/0.94/1.5 false wakes per hour on the
Dinner Party Corpus. Okay Nabu is an older model here than there, so it gets the same steps, not their values (own
measurement above: one false accept in 21.6 h at 0.90/5). The default stays 0.97. A change loads the detectors again
(`stale`). `wakeword-check` also tries every model at 0.83. While listening and answering, music drops by 40 dB instead
of 20 (settings schema 4 moves a stored 20, the old default, once). The mixer keeps the voice
assistant's lowering apart from the announcements' (`DuckVoice`, `Duck`): before, an announcement ending during a
conversation brought the music back to full volume. Tests `TestWakeSensitivity`,
`TestWakeSensitivityLimits`, `TestListeningDuckingMigrates`.

What the speaker did not react to (`voice_hear.go`): "wake word almost heard" with the highest window mean (from 0.5 on;
at or above the limit if it fell into the second after a start or a detection, which does not count), "only digital silence" after 10 s of zeros (both together 30
lines an hour at most), and with every line about the word the loudest block of
each of the last ten minutes. So a stretch without an answer shows afterwards whether the word was too weak or there was no
sound. The p of a detection says nothing about that: it is taken when the limit is crossed, so it is always just above it.
Numbers only, never sound. Silence is only written down, the recorder is not started again for it: whether the sound
processor also sends zeros when all is well has not been measured. Tests `TestHearing*`.

Wake words from Home Assistant (ESPHome link), as linux-voice-assistant does it: microWakeWord models in Home
Assistant's `config/custom_wake_words` (a `.json` with the `.tflite` next to it; Home Assistant reads the folder at
start) come with every configuration request. Usable offers (type micro, size up to 512 KB, a SHA-256, an http(s) URL;
at most 32 looked at) appear in the wake word selects as "Download from HA - <phrase>". Choosing one downloads the
description and `<id>.tflite` from next to it, compares size and SHA-256 with the offer before anything parses it,
runs the check above and installs it as `ha_<id>`; a newer selection cancels a running download, and a changed hash
means a new download. Because the name then changes, the speaker closes the API connection after a second (not
during a voice request), Home Assistant reconnects and reads the list; after that handshake once more, so that with
one active word Home Assistant restores its first select if that name went away. Uploading, deleting or hiding a word
in the web interface runs the same reconnect. Every handshake reports all active words: Home Assistant keeps a
select only while its word is both offered and active, and it never restores the second select by itself, so a
handshake that leaves a word out shows "No wake word" there for good, and the next change in Home Assistant would
send the word list without it. Before, the last handshake reported only the first word, and after every update the
first handshake came before the start had checked the own models again (they are not usable until then), so the
second select fell to "No wake word" while the speaker still listened. Now the configuration waits up to 4 s for the
check of the words in the two slots (those are checked first; Home Assistant waits 5 s). Left: with two words active,
a select whose word changes its name (a "Download from HA" entry once it is installed) shows "No wake word" until it
is chosen again. Tests `TestESPHomeWakeWordsAfterUpdate` (failed before: first handshake after an update
had only `hey_jarvis`), `TestESPHomeExternalWakeWord`.

### Rulings (decision, why, cost if wrong)

- **Voice allowlist holds IP literals only** (from *Allowed address*, or the Home Assistant URL when its host is an
  IP). A name is resolved only on request in the interface, shown, and saved by the user. Why: a spoofed DNS/mDNS
  answer must not open the port. Cost: users with a hostname URL must press one button once.
- **Wi-Fi thresholds** are conservative: roaming needs three poor checks, five minutes on the access point and a
  clearly better one (8 dB); reassociation only when nothing gets through, with a growing wait. Why: a needless roam
  cuts audio. Cost: recovery from a truly hung driver is slower.
- **Partial device saves** (only sent fields change). Why: stale tabs overwrote settings. Cost: none known; an API
  client relying on "missing = cleared" must send an empty value.
- **alsa-quiet filters only the two exact vendor trace patterns.** Cost: a real ALSA error with that shape would be
  hidden (none known).
- **Microphone is the DSP's processed speech channel** (`afterparty_mic` = left channel of `dsp_dsnoop`, 48 → 16 kHz
  speexrate). Why: it is echo-reduced; the raw channel heard the speaker's own audio louder. Cost: if the vendor DSP
  is reconfigured the channel could change.
- **Upstream default mode stays `wake`** (Home Assistant detects). `local` is opt-in. Why: upstream users expect the
  old behaviour. Cost: users must pick local to get on-device detection.
- **"Jarvis" alone is not offered:** no such model exists; training one is out of scope.
- **Sigmoid in float**, not TFLite's integer LUT: result within 1/256, below the cutoff's resolution.
- **Detection decision exactly as ESPHome's micro_wake_word:** integer cutoff `int(cutoff*255)`, sum of the window
  above cutoff × window, window starting from zeros, a 1 s pause after start and after a hit that only runs while the
  probability is below the cutoff. The third round compared the mean against cutoff/256, which was slightly stricter
  and missed borderline words.
- **Wake word models follow the newest version.** `tools/build-wake-models.sh` (run by `build.sh`
  on every build) fetches the current `models/v2` files over HTTPS from the official collection, without a pinned
  version or checksum, prints the commit and the checksums, writes them to `share/wake/SOURCE` on the device, and
  fails the build if a download fails or a model does not load and run (`cmd/wakeword-check`).
  **Mitigation:** a fetched model is untrusted input. The loader bounds-checks every table,
  shape and buffer, caps tensor sizes, recovers instead of panicking, and is fuzzed (`FuzzLoad`, `FuzzSplitV`). The
  build refuses a model that does not load, fires on silence, misses its own sample clips (`src/wakeword/testdata/
  <word>_*.wav`, at least two of three step phases) or fires on any other clip (other words, plain speech). No model is committed
  for shipping; `src/wakeword/testdata/hey_jarvis.tflite` stays as a test fixture because the bit-exact tests compare
  against reference vectors computed from exactly that file. Cost: a new upstream model version that needs an
  operation the interpreter lacks fails the build until it is added (that happened with SPLIT_V in Okay Nabu, which
  the third round shipped unloadable; fixed).
- Left as they are after review: Bluetooth agent's first D-Bus attempt at boot fails and its retry succeeds 3 s
  later (log line only); bluealsa "Missing RTP packet"/one AAC frame error occur at stream start (sender restarts its
  sequence; bluealsa's quirk handling engages); castrecv's "gst-launch terminated" is the normal end of a cast and one
  TLS EOF was a client hang-up; sockets on `::` are dual-stack listeners while IPv6 is disabled on the device, so the
  IPv4 firewall covers them; the periodic "DHCP name reported" is the lease renewal. Not fixed (cosmetic): UPnP
  controllers ask for gmrender's icons, which are not shipped.

### Building with rootless podman

The build scripts call `docker`. A small `docker` wrapper earlier in `PATH` maps it to rootless podman and refuses
`--privileged`, `--cap-add`, host networking/namespaces and mounts outside the repository:

```sh
mkdir -p <wrapper-dir>
cat > <wrapper-dir>/docker <<'W'
#!/bin/sh
REPO=<path-to-fork>; prev=""
for a in "$@"; do
  case $a in --privileged*|--cap-add*|--network=host|--net=host|--pid=host|--ipc=host|--userns=host|--security-opt*|--network|--net)
    echo "refused $a" >&2; exit 2;; esac
  if [ "$prev" = -v ] || [ "$prev" = --volume ]; then
    case $(realpath -m "${a%%:*}") in "$REPO"|"$REPO"/*) ;; *) echo "refused mount $a" >&2; exit 2;; esac
  fi; prev=$a
done
exec podman "$@"
W
chmod +x <wrapper-dir>/docker
PATH=<wrapper-dir>:$PATH DRUN_COPY=0 tools/build-sendspin-cpp.sh   # likewise the other tools/build-*.sh
bash tools/build-afterpartyd.sh
bash scripts/assemble.sh <out>/data --target invoke
```

Registry for short image names (`registries.conf`): `unqualified-search-registries = ["docker.io"]`. Containers run
with `--rm`; sources are checked against the commits/checksums in the scripts.

### Device test checklist (third round)

- **Wi-Fi:** a day of normal use → the daemon log has no "WLAN" actions; pull the router's power for 5 minutes →
  one reassociation after it is back, audio resumes.
- **Sendspin:** set the server under Device → save another section → the server is still there; play from Music
  Assistant → audible; `sendspin.log` shows no "Discovered server" after "Connected"; thread count of
  `sendspin-player` stays flat over a day.
- **Time zone:** change it in the interface → `date` on the speaker and the log time follow at once and after a
  reboot; an alarm rings at the set local time.
- **Outages:** stop the daemon for 20 s with the page open and a field edited → banner, no reload, input kept.
- **Microphone release:** switch voice off → no `arecord` left (`ps`).
- **Voice allowlist:** hostname URL and empty *Allowed address* → port closed, interface says what is missing; press
  "Look up from the Home Assistant URL", save → works; another computer cannot connect to port 10700.
- **Wake word (local):** say "Hey Jarvis" at 1, 3 and 5 m, with and without music at normal volume → chime, blue
  LED, answer; an hour of TV or music → count false wakes; mute → no LED, no `arecord`.

## Fourth round: ESPHome instead of the Afterparty integration and Wyoming

Home Assistant can now add the speaker through its core **ESPHome** integration, like its own voice devices. Setting
*Connection to Home Assistant* (`homeAssistant.link`): `legacy` = Afterparty integration (API keys) + Wyoming
satellite, `esphome` = ESPHome native API. In `esphome` mode the Wyoming listener and its mDNS entry are off and every
API key is refused (`403`); MQTT, Music Assistant/Sendspin and Cast are unchanged.

- `src/esphomeapi/`: protobuf codec for the needed messages, Noise `Noise_NNpsk0_25519_ChaChaPoly_SHA256` (no
  plaintext mode: a plaintext hello gets "Bad indicator byte", which aioesphomeapi reports as "requires encryption"),
  server; API version 1.13. Loader-style hardening: field and nesting limits, a recover per connection, fuzzed
  (`FuzzUnmarshal`).
- `src/afterpartyd/esphome*.go`: the device. The key (32 random bytes, Base64) is created on the device in
  `esphome.key` (temp file + rename, 0600), shown only to a logged-in browser session (`GET /api/esphome/key`), never
  logged. In front of the listener: the voice allowlist (IP literals only; empty = port closed). mDNS
  `_esphomelib._tcp` with `friendly_name`, `version`, `mac`, `platform`, `board`, `network`, `api_encryption`.
- Voice: the satellite core (microphone, wake word on the device, ducking, light ring, timers) talks to Home Assistant
  through `voiceLink`; Wyoming and ESPHome are two implementations. After the wake word the speaker sends a
  `VoiceAssistantRequest` (phrase, `volume_multiplier` 1.0) and audio over the API until speech-to-text ends (at most
  20 s); before it, no audio leaves the device. The answer arrives as a URL (`TTS_END`) and is played on
  `afterparty_announce`; continued conversations listen again; announcements (with pre-announce chime) answer
  `VoiceAssistantAnnounceFinished`; timers become own timers as with Wyoming; the wake word list and selection go
  through the voice assistant configuration messages (Home Assistant shows its wake word select).
- Media: every URL from Home Assistant (media, announcements, answers) passes `mediaurl.Check`, is downloaded by the
  daemon (`mediafetch.go`: no proxy, timeouts, at most 5 redirects, each checked again) and fed to
  `gst-launch-1.0 fdsrc fd=0 ! decodebin ! ...` over stdin. The URL never reaches a shell or a pipeline description.
- Fixed on the way: a running capture now restarts when the listening mode or wake word changes (before, switching
  from button to local mode during a capture streamed to Home Assistant continuously until the microphone restarted).

### Entity parity (Afterparty integration + Wyoming → ESPHome)

| Before | ESPHome entity | Notes |
|---|---|---|
| media_player: volume set/step, mute, stop | media_player `speaker` | same handlers (`vol`, `RadioStop`) |
| media_player: play_media, announce, browse | media_player play_media / announce | Home Assistant converts to FLAC 48 kHz through its proxy; browsing is done by Home Assistant |
| media_player: select_source (stations) | select `radio_station` | ESPHome media players have no source list |
| (none) | media_player play/pause | pause stops the stream (live radio cannot pause); play resumes the last station or restarts the last URL |
| sensor `soc_temperature`, `wifi_signal` | sensors `soc_temperature`, `wifi_signal` | diagnostic |
| sensor `active_source`, `next_alarm` | text sensors `active_source`, `next_alarm` (timestamp) | |
| sensor `voice_state`, `last_heard` | assist satellite entity (Home Assistant) | Home Assistant's satellite shows the state; the heard text is in its pipeline debug view |
| switch `voice_microphone` | switch `microphone` | on = listening allowed |
| buttons briefing, voice, stop_all, chime | buttons `briefing`, `listen`, `stop_all`, `chime` | |
| MQTT-only: alarm stop/snooze, timer dismiss, pairing, sleep timer, light ring | buttons `alarm_stop`, `alarm_snooze`, `timer_dismiss`; switch `bluetooth_pairing`; number `sleep_timer`; light `light_ring` (RGB, brightness, effects Static/Spectrum/Level/Pulse) | added because they exist in the device |
| (none) | button `restart` | restarts the daemon (there is no reboot endpoint) |
| service `afterparty.announce` (url) | media_player announce / assist_satellite.announce | |
| service `afterparty.announce` (tone, volume) | not mapped | ESPHome has no per-announcement tone or volume; tones stay on buttons, MQTT and the web API |
| service `afterparty.action` | not mapped | arbitrary action names; the common ones are buttons |
| service `afterparty.briefing` | button `briefing` | |
| Wyoming satellite (wake word, STT/TTS, timers) | voice assistant (API audio, timers, announce, start conversation) | wake word always on the device |
| hardware button events (MQTT) | not mapped | MQTT keeps them; the integration never had them |

### Rulings (decision, why, cost if wrong)

- **Licences:** ESPHome's `api.proto`/`api_options.proto` are MIT (only ESPHome's C++ runtime is GPLv3); message
  layouts and numbers were taken from them. aioesphomeapi (MIT) is a test client only. linux-voice-assistant
  (Apache-2.0) was studied for the flow, no code copied. The Noise specification is public domain. Recorded in
  `src/esphomeapi/NOTICE`. Cost: none known.
- **Default `legacy` for new installs.** Why: upstream users have the
  integration installed. Cost: new users must pick ESPHome.
- **Wake word always on the device in ESPHome mode** (`wake` is treated as `local`). Why: no audio leaves the speaker
  before the wake word. Cost: Home Assistant-side wake word engines are not used.
- **No SPEAKER feature; answers come as URLs**, played through the same fetched path. Why: one playback path with the
  URL check. Cost: answers start after Home Assistant has the whole file (a moment longer than streamed audio).
- **Formats declared: FLAC 48 kHz** (2 channels media, 1 channel announcements). Why: the device has `flacparse`/
  `flacdec`; Home Assistant converts everything to it. Cost: none known.
- **API keys refused in ESPHome mode,** including keys of other Afterparty speakers. Why: the instruction turns the
  integration's API surface off, and keys cannot tell an integration from a peer. Cost: peer control of this speaker
  stops in ESPHome mode; the web interface (session) is unaffected.
- **Subscription bits ignored:** audio always goes over the API. aioesphomeapi sends 4 for API audio while `api.proto`
  names 1; Home Assistant chooses the path from the device's feature flags anyway.
- **Media fetched by the daemon does not reconnect** (unlike web radio). Why: Home Assistant URLs are finite files
  through its proxy; retrying would replay them. Cost: a live stream sent from Home Assistant ends on a network error.
- **Test dependency aioesphomeapi follows updates** (no pin; `tests/esphome/run.sh` installs the newest into a venv
  outside the repo and skips without network).
- **Not changed:** web radio still passes the station URL to `uridecodebin` inside the gst-launch
  description; `mediaurl.Check` keeps it a single token (no whitespace, quotes, backslash). The ESPHome path does not
  use it.

### Device test checklist (fourth round)

- Switch *Connection to Home Assistant* to ESPHome → port 6053 open only for the allowed address, `ports.afterpartyd`
  lists `tcp 6053 esphome`, port 10700 closed, an API key gets `403`.
- Add the device in Home Assistant (ESPHome, port 6053, key) → entities as in the table; wake word select shows Hey
  Jarvis.
- Say "Hey Jarvis, what time is it" → chime, answer on the speaker, music ducked meanwhile; set a 1-minute timer by
  voice → rings on the speaker; announce from Home Assistant → plays, music ducked.
- Media player: play a media source, pause, play, volume, mute; select a station; light ring on/off/effect/colour.
- Wrong key from another client → refused; switch back to legacy → Wyoming and API keys work again.

## Fifth round: log output in English

Everything the daemon, its helpers and the device scripts write to logs is English now: `afterpartyd.log`,
`hook.log`, the service logs, the update and install scripts, the rotation note ("Log truncated") and errors that
reach a log. The web interface keeps both languages; API errors still carry `error` (German) and `errorEn`.

### Rulings (decision, why, cost if wrong)

- **Logs are English only, no translation layer.** Why: logs are read when something is wrong, often together with
  people who do not read German; a second language in logs doubles the text to maintain. Upstream is German-first, so
  this lives in commits of its own that upstream can take or drop. Cost: German-speaking owners read English logs.
- **One place turns errors English:** `logf` writes every error argument in its English version (`english(err)`), so
  bilingual errors (`uiErrorf`) need no change at their call sites. `Error()` stays German because tests and the
  API's `error` field use it.
- **Prefixes translated once and kept stable** for grepping: "Voice assistant:", "ESPHome API:", "ESPHome: <what>",
  "Wi-Fi:", "Announcement:", "Playback …", "Web radio …", "Alarm …", "Timer …", "HTTPS:", "Watchdog:", "Update:".
- **Code comments stay German** (not user-facing); the test that finds untranslated errors now also refuses German
  text in log calls (`logf`, `logErr`, `logSave`, `log.Printf`, …).
- **Announcement names are logged on one line,** at most 80 characters (Home Assistant often passes the whole text).
- **Syslog severity** still treats lines containing "fehler" as errors, so old lines in rotated logs keep their level.

## Voice output: accurate end and no talking over itself

Found in real use: a Home Assistant script announced on the speaker (with chime) about a second into the assistant's
spoken reply, and both played at once. Home Assistant's satellite also stayed "responding" far past the reply, once
without ever returning to idle. Causes: the reply played on its own player, outside the announcement queue; and the
device never sent `VoiceAssistantAnnounceFinished` after a reply. Home Assistant's ESPHome satellite leaves
"responding" only on that message (ESPHome sends it for replies and announcements alike).

### Rulings (decision, why, cost if wrong)

- **End of every reply is reported** with `VoiceAssistantAnnounceFinished` when its audio has ended, also when it was
  stopped or failed (`success` false), and at `RUN_END` when Home Assistant announced a reply (`TTS_START`) but sent no
  audio. Why: that is what ESPHome firmware does and what Home Assistant waits for. Cost: none known.
- **One voice output at a time.** Replies and announcements share one queue. An announcement arriving during a reply
  waits for it, chime and text together with nothing in between. Then the device sends one message for both, after the
  announcement: Home Assistant's announce call waits for the next such message, and a message at the end of the reply
  would end the announcement early. A reply waits for an announcement that is already playing. Cost: a long
  announcement delays a reply.
- **A waiting announcement ends the conversation:** no follow-up listening after the reply (Home Assistant cancelled
  the pipeline when it announced); `start_conversation` of the announcement still applies.
- **Announcement during listening or thinking:** the microphone stops first, as on ESPHome devices.
- **Wake word during an announcement:** stops it and the ones waiting (each reported with `success` false, before the
  new request starts), then the speaker listens. ESPHome's Voice PE configuration only stops the
  announcement and needs a second wake word to listen. Why: one wake word does what the person evidently wants. Cost:
  saying the wake word to silence an announcement also opens a conversation, which ends on silence.
- **Wake word while a timer rings:** stops the ringing and does not listen (as Voice PE). A ringing timer is an alarm
  tone on the music path, not a voice output: replies and announcements do not wait for it; it is ducked under speech
  like music and stops by itself after 60 s. Cost: someone who wanted to ask something must say the wake word again.
- **Wake word during a reply:** unchanged (not detected, the reply could contain it).

### Device check

Ask a question whose answer is followed by an announcement from Home Assistant: the announcement starts after the
reply, chime first; the satellite goes `responding` → `idle` once, right after the announcement.

Done on the speaker: a 7-second announcement from Home Assistant took the satellite `idle` → `responding` → `idle` in one
cycle, idle within milliseconds of the end. A second announcement sent while the first played was refused by Home
Assistant itself (one announcement per satellite at a time), so it never reached the device. An announcement during a
spoken reply (the original case) needs speech and is left to normal use.

## Space on /data during updates

The speaker's `/data` holds about 123 MB; the fork's binaries take most of it. During device testing it dropped to
8 MB free, because test backups were kept on the device next to the updater's own rollback copy.

### Rulings (decision, why, cost if wrong)

- **The web updater checks space before it writes anything.** Download: the announced size, or without one, at most up
  to the reserve (then the partial file is removed). Upload: the package size. Unpacking: the exact unpacked size from
  the signed package, instead of the earlier guess (four times the compressed size, far too low for well-compressing
  binaries). Each refuses with "not enough space on /data: the update needs N MB plus 8 MB reserve, M MB are free".
  Why: a full `/data` fails midway and leaves settings unsaveable. `apply-update.sh` needs little more after staging
  (replaced files stay in `.prev` as hardlinks), and `install.sh` already checks before staging. Cost: an update needs
  8 MB more than its size.
- **No test backups on the device in normal operation.** The updater keeps only `.prev`, which the hook drops after a
  confirmed update when less than 60 MB are free. Backups made for testing belong off the device; nothing in the code
  creates them.

## Own update key and repeatable installs

The fork installs packages that upstream's web updater must never replace: an upstream release over the fork would
drop ESPHome mode and the hardening. Further speakers are set up from stock firmware the same way.

### Rulings (decision, why, cost if wrong)

- **The update key is install-time configuration, not a repository value.** `install.sh --update-key FILE` sets
  `UPDATE_PUBKEY` (and checks `--prebuilt`/`--package` against it); without the option nothing changes from upstream
  (`docs/release-key.pub`). The fork's own key pair lives outside any repository; only its public half goes to the
  speakers. Why: the key choice belongs to whoever installs, and upstream keeps its defaults. Cost: an installer who
  forgets the option gets the repository's key (in this fork: none, so updates only via `install.sh`).
- **A plain update with `--update-key` also replaces the key on the speaker** (a one-line edit of the config over
  SSH), so switching an existing speaker needs no new config file.
- **The web updater checks the release's signature against the speaker's key before offering it.** A newer release
  whose signature does not verify with `UPDATE_PUBKEY` is shown as "published, but not signed with this speaker's
  update key" and cannot be installed from that page; the install path refuses it with the same text. When the
  signature cannot be fetched or no key is set, the check stays as before (the install verifies anyway). Why: offering
  an update that is then refused is confusing; installing it would be worse. Cost: one more small request per check.
- **`afterpartyd -update-file PKG` installs a package over SSH with the web updater's checks** (key, device, newer
  version, space). Why: lets the key switch be verified on the device without a release page.
- **Per-speaker settings are applied through the speaker's own API** (`scripts/configure.sh`, `install.sh --settings`),
  not by writing `afterpartyd.json`. Why: the API checks every value (voice allowlist as IP literals, wake-word name)
  and applies it at once; a partial JSON file would be merged with defaults only in part. Cost: needs the web password
  at install time (`--web-password-file`).
- **`install.sh --esphome-key FILE` puts a prepared ESPHome key on the speaker** (0600), one file per speaker kept
  outside the repository, so Home Assistant can be given the key before the speaker first starts.
- *(Superseded in the sixth round, see "Updates read the package once".)* **Every update path verifies and unpacks one private copy.** Download, web upload and `-update-file` first copy the
  package into a new file under `/data/afterparty` (created exclusively, 0600, never through a symbolic link); the
  signature check and the unpacking read that same open file. Signatures are read into memory (at most 4 KB). Package
  and signature given by path must be regular files, not links. Why: verifying by path and then opening the
  file again for unpacking would let a swap in between install something unverified; one open file closes that gap. Cost: the package takes its size on `/data` once more for the CLI path (checked before copying).
- **The web updater unpacks only files that differ from the installed ones** (content compared, as `install.sh`
  does; `VERSION` and `.remove` always). Why: a full Invoke package unpacks to almost 60 MB, while `/data` has about
  50 MB free, so every update from the web interface would have been refused for lack of space; `apply-update.sh`
  already handles a partial stage (that is how `install.sh` works). Cost: hashing the installed files once per update
  (seconds on the speaker).
- **Secrets stay off command lines.** The web password and Wi-Fi passphrase can come from files
  (`--web-password-file`, `wifi-setup.sh --pass-file`); `configure.sh` and `wifi-setup.sh` pass them to curl on stdin.

## Sixth round: whole-device review follow-ups

A read-only review of the running speaker found issues that matter once more speakers join: every speaker was
called "HK Invoke", one had a network name with a space, updates from a file could run out of space, and a few
defaults (plain HTTP, watchdog off, a vendor polling loop) were left from earlier rounds.

### Rulings (decision, why, cost if wrong)

- **Network names are checked** (letters, digits, hyphens, at most 63 characters, no hyphen at either end), in the web
  interface and in `install.sh` for a settings file. Why: a name with a space ("Studio Speaker") is not a valid host name;
  routers and mDNS mangle or drop it. Cost: existing invalid names stay until changed (nothing is rewritten silently).
- **`install.sh --require-name`** refuses a settings file without a speaker name of its own (empty or the default
  "HK Invoke"). Why: with several speakers, Cast, Sendspin, Bluetooth and Home Assistant (whose entity IDs come from the
  name at adoption) cannot tell identical names apart. Optional, so a single-speaker install keeps the default.
- **Updates read the package once and keep only what changes.** Download, web upload and `-update-file` stream the
  package through one pass: the checksum covers every byte read, and while reading, each file is compared with the
  installed one; only differing files (plus `VERSION` and `.remove`) are written to the stage, after a space check per
  file. `apply-update.sh` gets the stage only if the checksum matches the signature; otherwise the stage is removed.
  The signature, device and version are checked before reading. Why: the private copy of the previous round cost the
  package size on `/data` (26 MB of about 51 MB free), leaving about 17 MB for changed files; a release that touches
  afterpartyd and sendspin would have been refused everywhere. The swap-proof guarantee stays: what is staged is
  exactly what was hashed, whatever happens to the source meanwhile. Cost: a package that turns out to be modified is
  noticed only at the end of the read (the stage is then discarded).
- **The release check can be switched off at install time** (`UPDATE_CHECK="off"` in the config): no request to the
  release page, the Update card explains how updates come instead, installing from the page is refused; uploading a
  signed package still works. Recommended for the fork: off. Why: the fork has no remote release feed, and the default
  source (upstream) would show "not signed with this speaker's update key" for every new upstream release. Cost: no
  update notice on the speaker; the maintainer pushes updates (`scripts/rollout.sh`).
- **`scripts/rollout.sh` pushes a package to several speakers in turn**, through `-update-file`, and waits for each
  confirmation (10 minutes without a failing service) before the next; it stops at the first refusal, rollback or
  missing confirmation. Before copying it checks the package against the speaker's own update key and the room in
  `/tmp`. Why: one bad release then reaches one speaker, not all. Cost: about 11 minutes per speaker.
- **`rollout.sh` copies into a fresh private directory per speaker** (`mktemp -d`, 0700, under `/tmp`), checks the
  returned path, uses only that path, and removes only it. Why: a fixed
  `/tmp/afterparty-rollout` could be planted beforehand by one of the speaker's non-root vendor users (a directory or a
  link) and redirect root's writes. The daemon's own checks (no links, signature over what is read) still apply.
- **The Wi-Fi signal is reported to Home Assistant only on a change of 3 dB or more, or every 5 minutes.** A missing
  value is reported at once. Why: the signal moves by 1-2 dB at almost every 30-second check, and each report is a row
  in Home Assistant's database (up to about 2,900 per speaker and day). Other states were already sent on change only.
  Cost: the graph is coarser.
- **Recommended: the web interface over HTTPS** (`WEB_TLS="on"`, self-signed, port 80 redirects to 443). The
  certificate is made on the speaker for its network name and addresses and stays in `/data/afterparty/web-tls.*`:
  update packages never contain it and `install.sh` never transfers it, so it survives updates. `configure.sh --cert`
  talks HTTPS only to the speaker whose certificate it was given (public key pinned); `install.sh` fetches it over
  SSH. Why: with plain HTTP the login password and session cookie cross the network readable. Cost: the browser warns
  once per speaker; a new IP address is not in the certificate (keep the DHCP reservation).
  `install.sh` must never read a failed SSH query as "HTTPS off" and then send the web password over plain HTTP.
  The speaker reports its own effective mode (`afterpartyd -web-tls`, the daemon's config reader, so quotes, spaces
  and repeated keys are read exactly as at start; a second parser in the shell could disagree). Plain HTTP only when SSH answered and the mode is exactly `off`;
  anything else, including an error or an older daemon, means HTTPS pinned to the certificate fetched over SSH, and
  if that fails the settings are not sent. If HTTPS is requested anywhere in the config or the settings file, HTTP is
  never used.
- **With HTTPS on, port 80 serves HTTPS too** (`tls_sniff.go`; only when `WEB_TLS` is on, so nothing changes for
  speakers without HTTPS). The first byte of a connection decides: a TLS ClientHello gets HTTPS with the speaker's
  certificate on port 80, anything else a redirect to `https://<host>:80/<path>`; 443 keeps serving HTTPS.
  `configure.sh --cert` (and so `install.sh`) talks HTTPS to port 80 first and falls back to 443, both pinned.
  Why: a network that routes between subnets may let only ports 22 and 80 through to the speakers; after the switch
  to HTTPS the interface was unreachable from there, and the network is not ours to change. Safety: a connection
  gets 10 seconds to send its first byte; the redirect keeps the Host header only if it is the speaker's own name
  (also .lan/.local) or the address it was reached at, otherwise it uses that address (no redirect to other
  servers). Cost: addresses carry ":80" (`https://studio-speaker.local:80/`), and a bookmark of `http://<speaker>/`
  still works through the redirect. The redirect is temporary (302): browsers keep a 301 for good, and one that had
  seen the old redirect to port 443 kept going there after the change (fix in such a browser: open
  `https://<speaker>:80/` once, or clear its cache).
- **Status, MQTT and ESPHome answer "unknown" while a status source is missing** (`orZero` in `web.go`): the status
  sources (Wi-Fi, system, Bluetooth, clock, MQTT, services) are function fields of the app. `newApp` sets them all
  before the web server starts, so the daemon itself never had a missing one; the test app did, and `GET /api/status`
  crashed there with a nil call (recovered by the HTTP server, visible only when the package failed). A missing
  source now gives empty values; `TestStatusWithoutProviders` covers it. `configure.sh` without `--cert`
  stops when the speaker redirects to HTTPS. Let's Encrypt speakers are not set up automatically (no pin possible).
- **Several speakers hearing one wake word: Home Assistant already handles it; no code in the fork.** Checked in
  Home Assistant 2026.12.2 (`assist_pipeline`): every run that starts with a wake word calls `accept_wake_word`,
  which keeps the time of the last wake-up per wake word phrase for the whole Home Assistant instance and refuses a
  second one within `WAKE_WORD_COOLDOWN` = 2 seconds with `DuplicateWakeUpDetectedError` (pipeline error
  `duplicate_wake_up_detected`). This also applies to satellites that detect the wake word themselves and start at
  speech-to-text, as long as they send the phrase: our ESPHome link sends it in `VoiceAssistantRequest`
  (`wake_word_phrase`, e.g. "Hey Jarvis"), and speakers with the same wake word send the same phrase. The first speaker whose
  request reaches Home Assistant wins, not necessarily the nearest one. The other one gets the error event, stops
  ducking and returns to idle; its status page then shows the Home Assistant error text until the next run
  (cosmetic; a later change could treat this code as a normal end). Check with two speakers in one room.
- **The vendor's `serviceport` init service is stopped at boot** (`stop serviceport` in `target_init`;
  `SERVICEPORT="on"` keeps it; `start serviceport` brings it back until the next boot). It runs `ifconfig` for a
  wired factory service port once a second, forking three processes each time, on a speaker that has no such port in
  use. The rest of the vendor stack stays: it is needed (light ring, buttons, audio) or unknown, and memory is ample.
- **Plain API errors and the signing tool are English** (`http.Error` texts such as "POST required", all `relsign`
  messages). The language scan now also checks `http.Error` and the `relsign` module. Why: these texts reach logs,
  scripts and (for signature errors) the update path, where the rest is English since the fifth round.
- **Recommended: the hardware watchdog on** (`WATCHDOG="on"`), with the existing brake (off after 3 starts
  without 30 minutes of stable uptime). An update does not trip it: the feeder is a separate process that
  `apply-update.sh` does not stop, and it only needs a heartbeat from the hook within 150 seconds, while the hook is
  replaced within a few seconds. Checked on a speaker: armed before an update, same feeder process afterwards, no
  "no sign of life" message, no restart. The Invoke's watchdog driver rounds the 60-second timeout up to 85 seconds.
- **Hook stalls and the watchdog** (later round). On a speaker the log showed "no sign of life from the hook" about
  twice a day, each time followed by "hook alive again" 5 seconds later: a hook cycle had taken more than 150
  seconds, and a little longer would have restarted the speaker. Nothing in the logs said which step was slow, so
  the hook now times each step of its loop with `/proc/uptime` (read by the shell itself, no extra process) and logs
  only steps of 5 seconds or more (`Hook: services took 12.3 s`); a normal cycle writes nothing. The slow step and its
  fix are recorded below once found.
  A restart by the watchdog must not cut off a ringing alarm or timer or a conversation with the voice assistant.
  afterpartyd writes `<uptime> <reason>` to `$AFTERPARTY_RUN/afterparty-busy` every 5 seconds while an alarm rings
  or is snoozed, a timer rings, or the voice assistant is not idle (tmpfs, removed afterwards). If the hook stalls in
  that time, the feeder keeps feeding and logs `restart deferred while alarm is active`, for at most 10 minutes from
  the start of the stall; after that, or once the note is older than 20 seconds (afterpartyd itself stuck), the
  restart comes as before. Music playback does not defer it.
- **Quiet start after a restart the firmware causes.** At every start the stock software (audio-ui, state "system
  booting") plays `S_311_d_pluggedin.wav` and the ring animation `L_311_d_pluggedin`; the same happens when podium
  restarts. A real power-on keeps that. Before the watchdog lets the speaker restart, it writes the marker
  `$D/quiet-boot` (removed again if the hook recovers); the hook, first thing at start, sees it, deletes it and lays
  silence over both files for 10 minutes: a WAV of the same length with the 44-byte header kept and zero samples,
  and an animation of the same length with all frames dark (the `.bin` files are plain 13 x RGB frames), made in the
  run directory and bind-mounted over the originals, then unmounted. The boot after that is normal again. A podium
  restart by an update (`target_update_restart`) does the same before `stop podium`. No time of day is involved (the
  clock may not be set at boot).
  Order rather than timing: init starts podium, and right after it dnsmasq, whose start script launches the hook.
  The hook puts the overlay in place first and only then restarts podium with the trimmed podium.conf (it does that
  on every boot); the start sound that is heard at boot comes from that restarted instance, which can only start
  after the overlay. What is left to timing is init's own first podium instance: it must not reach "system booting"
  before the hook stops it (it did not on the boots measured). There is no earlier hook point on the read-only
  image: everything init runs before podium is read-only, and nothing on the data partition is executed before it.
  So a miss is made visible instead: during the quiet window the hook reads logcat once audio-ui has played
  `S_311` and logs either `Quiet start: start sound played silenced (<time>)` or `Quiet start missed: start sound
  played before the overlay (<time>)`. Which lines are new is decided by order, not by clock: the overlay keeps a
  copy of the `S_311` lines logcat already holds, and only lines not in it count as played after it (at boot the
  clock is still unset, so timestamps from before and after sync do not compare).
- **Start-up sound: a chime instead of the developer warning (setting).** The rooted image
  (`Barracuda_rooted_libre-11.1842.0`) replaced the stock start sound `S_311_d_pluggedin.wav` (`podium` links to
  `cortana`) with speech: "This firmware is intended only for developers and is unsafe for normal use" (22050 Hz
  mono, 4.2 s, read back by speech recognition at its own rate). audio-ui plays it in "system booting" at every
  power-on. The high voice is in the recording (median pitch about 270 Hz), not a wrong sample rate, and no debug
  property is involved. The same image replaced `tts_en-US/C_403_d_firstupdate.wav` and `C_406_o_oobeerror.wav` with
  joke lines; only the Cortana app plays those, and it is removed from `podium.conf`. The stock chime is not on the
  speaker or in the local images (both are this rooted build). Ruling: setting *Start-up sound* (Speaker section;
  Home Assistant select `Start-up sound`): chime (default), original (the warning), off (silence), own (the one
  uploaded under Sounds, offered only then). The chime was chosen offline from the stock sounds against the ones
  people hear (pairing `S_307`, connected `S_308`, cancel `S_304`; Afterparty's wake and chime tones are in C
  too): those are soft mallet tones in C major, G4 to G5, with the second harmonic about 31 dB down and nothing
  above. `S_308` fits best but means "a phone connected", and `S_301_d_micon` means "microphone on"; `S_106` (the
  first pick) is in E-flat and brighter, so off-key next to them. The chime is an excerpt of `S_104_c_thinking`
  (Cortana's "thinking" loop, never heard here since that app is gone): 0.51 to 1.55 s, C5-G5-C5-G5 with its own
  decay, the last 80 ms faded, about 1 s; its harmonics are within 4.5 dB of the family's, as close as `S_307`.
  Loudness matched: +4 dB to -26.1 LUFS, the level of `S_307` (`S_308` -24.3, `S_304` -29.1; the spoken warning was
  -14.9 LUFS with peaks at 0 dBFS), measured on the converted file (22050 Hz mono like the original). Built on the vendor
  sound replacement: the state is only the `sounds/vendor.map` entry, which the hook mounts at boot before it
  restarts podium, so "original" is the plain unmount and nothing on the read-only image changes; SSH and the
  firewall are untouched. The quiet start stays on top: while its overlay is in place a change is only written down
  and mounted once the overlay is gone. The default is set once on the first start with this version (marker
  `sounds/start.chosen`) unless an own sound is already in place; after that every choice stays, "original"
  included. The fork replaces the warning by default. Cost if wrong:
  one sound at power-on. Tests `TestStartSoundDefaultChime`, `TestStartSoundChoices`, `TestStartSoundOwn`,
  `TestStartSoundWaitsForQuietStart`, `TestStartSoundWebAndESPHome`, `TestStartSoundChimeExcerpt` (new; did not
  compile before).
- **No click when playback starts: the output stays open after its first use.** Every start of the hardware
  output (card 1, the WM8904 behind the shared `dmix`) clicked: with the speaker's own microphones (`dsp_dsnoop`,
  2 ms windows) one second of pure digital silence gave an impulse 25-40 dB above the room floor about 0.1 s after
  the start, at volume 0.15, 0.27 and 0.50 alike, so it is the hardware starting (I2S clock, amplifier), not the
  first samples; a fade-in cannot help. Stopping and the codec powering down 5 s later are silent. A longer
  `pmdown_time` does not help (the next start still clicked). With the output held open, starts more than 5 s apart
  stayed at the floor (rise 0 dB) and the floor itself did not change (no hiss). The stock software closes the
  output whenever nothing plays, so every music start clicked. Ruling: `output_keep.go` attaches, once anything
  has opened the output (start sound, music, announcement), an `aplay` on `afterparty_sink` that writes one buffer
  of silence and then blocks on stdin: the output keeps running with silence and no CPU. It never opens a closed
  output itself, so it adds no click of its own (the one click left is the first start after boot, which the
  start sound already causes today). If aplay ends, it attaches
  again after 10 s; when afterpartyd ends, stdin closes and the output is released. Measured on the speaker
  (rise of the 2 ms level over the room, microphone channels 0/1, two starts each): before 40.4/31.7 and
  32.5/26.2 dB at volume 0.15, 24.0/26.1 and 25.5/25.5 dB at 0.27, 31.4/28.5 and 12.3/12.1 dB at 0.50 (the last
  with a loud room); after at most 0.4 dB at all three. The keeper used 0 CPU ticks in 30 s and 1.4 MB RSS. Cost if
  wrong: the amplifier stays powered while idle. Tests `TestOutputKeeperHoldsAfterFirstUse`, `TestOutputKeeperRestartsWithBackoff`,
  `TestOutputKeeperStopReleases`, `TestOutputKeepInvoke` failed before (did not compile).
- **Recommended: release check off, speakers named after their room.** `UPDATE_CHECK="off"`, so the page shows no permanent
  "not signed" or "no release" message; updates come from `scripts/rollout.sh`. Speakers are named after their room
  (e.g. "Kitchen Speaker", network name kitchen-speaker); Home Assistant keeps the names and entity IDs set there.
- **Test harnesses without a device:** `tests/first_install_test.sh` runs a whole first installation with adb, ssh
  and curl replaced by scripts over a directory tree; `tests/update_rollback_test.sh` runs the real daemon and
  `apply-update.sh` from a signed package through to a rollback; `TestESPHomeStateRate` counts the state messages
  of an hour.

## Seventh round: per-speaker lockdown

A kernel review (3.8.13, no vendor updates) ended with: keep the kernel, close what userspace and settings can close.
Everything below is a per-speaker setting, off until the speaker's config says otherwise, so upstream behaviour is
unchanged. The recommended setup turns them on.

### Rulings (decision, why, cost if wrong)

- **Kernel settings with `HARDEN_SYSCTL="on"`**: no ICMP redirects (accept, secure, send) on all interfaces, broadcast
  pings and bogus ICMP errors ignored, `kptr_restrict=2`, `dmesg_restrict=1`, `sysrq=0`, protected symlinks and
  hardlinks. Two TCP fixes the kernel lacks are emulated: `tcp_challenge_ack_limit` raised (CVE-2016-5696, only while
  it still has the vulnerable default 100) and `tcp_sack=0` (CVE-2019-11477/11478/11479, only on kernels without
  `tcp_min_snd_mss`). The hook keeps the original values in `/run` and writes them back when the setting goes off; a
  reboot restores them anyway. Why: these are the kernel issues reachable from the LAN that a setting can close.
  Cost: without SACK, TCP recovers more slowly from losses on a bad link (streams are buffered; watched in the soak).
- **Sources per port with `FIREWALL_FROM`** (`"ports=addresses ..."`, e.g. web interface only from an admin subnet,
  ESPHome and Cast only from Home Assistant). It narrows ports that are open anyway; it never opens one. A new or
  changed value is on trial for 5 minutes and dropped again unless confirmed from a new SSH session
  (`sh /data/afterparty/hook.sh --confirm-firewall`), so a typo cannot lock the speaker out for longer than that.
  The kernel has no `owner` match, so this filters by source address only. Why: the services behind these ports parse
  network input with old libraries; fewer peers, fewer chances. Cost: a client from another address (a phone casting
  directly, the web page from a laptop on another subnet) is refused; that is the point, but it surprises.
- **dnsmasq without root with `DNSMASQ_USER`.** Names come from the device's Android table, not `/etc/passwd`:
  `shell` (2000) works, `nobody` does not (dnsmasq would stop at boot and take the autostart with it). The hook
  therefore tries a name in a short probe run first and keeps root if it fails. The autostart script still runs as
  root (dnsmasq's helper process keeps root for it). The vendor's nameserver and hosts files are readable only by
  their owners, so the hook keeps copies in `/data/afterparty-dns` (not in `/data/afterparty`, which only root may
  enter: dnsmasq re-reads both files after dropping root). Takes effect from dnsmasq's next start (reboot).
- **The Cast player runs as its own user with `CAST_PLAYER_UID`** (a number nobody else uses, e.g. 23456).
  gst-launch, which parses media from the network with the device's 2016 demuxers and decoders, runs without root,
  without groups and without capabilities. `/data/afterparty` holds keys and credentials and stays closed to it; the
  player gets a readable copy of the audio chain in `/run/afterparty-players/cast` and its own home beside it. The receiver
  itself stays root (it needs nothing from root either, but runs inside the daemon's process tree; next step if Cast
  stays). Cast is meant as a fallback until Sendspin has passed its soak test; after that it can be switched off.
- **Bluetooth off means radio off.** `SERVICE_BLUETOOTH="off"` now also soft-blocks the Bluetooth controller (rfkill);
  the hook unblocks only what it blocked itself. Why: with the daemons stopped, the controller and the kernel's
  Bluetooth stack could still answer nearby devices.
- **The vendor sshd can no longer start.** The stock image starts `dropbear 2016.72 -B` (root with an empty password,
  the same host key on every Invoke) from init at boot. `boot.sh` stops it as soon as dnsmasq runs the autostart (once
  Wi-Fi is up); the hook covers each vendor dropbear binary with a stub that prints "vendor dropbear disabled by
  Afterparty" and fails; and the fallback when our own dropbear does not start is now our dropbear with a fresh host
  key in `/run`, no longer `start sshd`. References to the vendor binary: init's `sshd` service (`/init.rc`);
  `/etc/init.d/dropbear` with its runlevel links (never run: the device boots through Android init, no sysvinit
  runlevels); and the links `dropbear`, `dropbearkey`, `dropbearconvert`, `sshd`, `sshd_keys`, `ssh`, `scp`,
  `dbclient`, which all point to `/usr/sbin/dropbearmulti`, `/usr/bin/dropbearmulti` or
  `/system/usr/bin/dropbearmulti`. The stub covers all of them, so the device's own ssh/scp client is gone too (nothing
  of ours uses it). A reboot removes the stubs until the hook runs again (seconds after Wi-Fi is up).
- **Our dropbear's version policy:** ours, not the vendor's, and it follows upstream Dropbear releases. The build
  default is the newest release tag with its checksum in `tools/build-dropbear.sh`; to update, change tag and checksum
  there, rebuild, release, roll out. Password login is compiled out (`DROPBEAR_SVR_PASSWORD_AUTH 0`): keys only, on
  every speaker, independent of any setting.
- **The vendor's mdnsd keeps running.** Its only clients are the vendor's LibreManager and `libwac_ark.so` (two
  connections on `/dev/socket/mdnsd`); none of our programs use it (Cast, Spotify, AirPlay and Sendspin announce
  themselves). Stopping it would need proof that LibreManager (setup, buttons, ring state) works without it, which
  takes someone at the speaker, and it would not close UDP 5353, which our own responders need. Cost if wrong: an old
  mDNS parser stays reachable from the local network (mDNS is link-local; `FIREWALL_FROM` can limit 5353 to the
  speaker's subnet if wanted).
- **Fixed: after a reboot the speaker reported a wrong volume** (Home Assistant 0, Music Assistant 100, while the
  speaker played at 37 %) until someone changed it. The daemon reads the volume once when it connects to the vendor's
  WAMP router, and at boot the vendor's volume service answers only a few seconds later (the hook has just restarted
  the Harman services); the failed read was ignored. It now retries every 3 seconds for up to a minute. Cost if
  wrong: "louder" in Home Assistant or Music Assistant would have started from the wrong value.
- **Releases refuse Go builds older than `src/`.** `make-release.sh` packs what is in `build/`, and `./build.sh` skips
  results that exist, so the first package with the volume fix still carried the old daemon (caught on the speaker:
  the fix's log text was missing from the binary). The Invoke release now stops when `afterpartyd`, `castrecv` or
  `btagent` is older than the last commit under `src/`.
- **Version strings come from `v*` tags only** (`git describe --match 'v[0-9]*'`). A local, non-release tag on the
  branch made the release tool refuse to sign.

## Soak follow-ups: Sendspin restarts, connection logs

A soak test restarted the Sendspin player four times while Music Assistant played to it. Each time the player was
back within seconds, but Music Assistant had dropped it from its group and the queue stayed stopped until someone
pressed play again. The same run showed two short drops of the Home Assistant connection that the log could not
explain, and a log that a browser tab filled within about an hour.

### Rulings (decision, why, cost if wrong)

- **SIGTERM says goodbye with "restart".** sendspin-go treated SIGTERM like Ctrl+C and sent `client/goodbye`
  "shutdown". aiosendspin removes such a client at once (no reconnect grace), takes it out of the playing group,
  and Music Assistant unregisters the player. With "restart" (or no goodbye) the server keeps the client and its
  group for 180 s and lets it rejoin the running stream. Every SIGTERM on the speaker is a restart (hook restart,
  update, reboot); switching the service off now also says "restart", so Music Assistant keeps a disconnected
  player for those 180 s before removing it. SIGINT (someone quitting by hand) still says "shutdown". The client
  also ends the WebSocket with a close frame, as the protocol asks. Music Assistant 2.11.1 still logs each such
  stop as close code 1006: on a goodbye it closes the connection itself, and its message loop reports that close
  as abnormal. Checked on the speaker: after a restart the player stays attached ("detached" no longer appears).
  Patch `tools/patches/sendspin-goodbye-restart.patch`.
- **client/state as the current spec has it.** Availability at the top level instead of the legacy `player.state`;
  timing fields and supported commands in every state (with the values servers assume when they are missing,
  so playback timing does not change); supported commands no longer in the hello. Two real bugs went with it:
  volume 0 and "not muted" were left out of every state (`omitempty`), so the server kept the old value after
  someone turned the speaker down to 0 or unmuted it; and every new connection reported volume 100, not muted,
  even after an in-process reconnect. The artwork role can be switched off (`-no-artwork`, or
  `SENDSPIN_PLAYER_NO_ARTWORK=true`, which the service sets: the speaker has no screen; players without the option
  ignore the variable). Patch `tools/patches/sendspin-spec-state.patch`.
- **Not done: encryption.** Music Assistant 2.11.1 still accepts unencrypted clients ("transition mode",
  a setting that defaults to on); aiosendspin says that tolerance will go. sendspin-go upstream is marked
  unmaintained, so no release will bring it.
- The patches carry their own tests (sendspin-go `go test ./...` passes with all four patches applied; run them on
  a host with the opus development headers, for example in a Debian container).
- **The ESPHome API logs why a connection ended:** "asked to disconnect" for Home Assistant's own goodbye, otherwise
  the read error (EOF, timeout, reset). A drop used to leave only "voice assistant disconnected".
- **The speaker pings a quiet Home Assistant.** With that log in place, the next soak showed the cause of such drops:
  "i/o timeout". The speaker closed a connection after 90 s without a message, on the assumption that Home Assistant
  pings every 20 s. But aioesphomeapi pings only while the device is silent (any message from the device cancels
  the due ping). A speaker that sends states often enough therefore got no pings, cut a healthy connection and
  dropped a voice request in progress. Now, as in ESPHome firmware, the speaker sends its own ping after 30 s
  without a message. Home Assistant answers it, and the 90 s limit only ends connections that really are dead.
  Cost if wrong: one small message per 30 s on a quiet connection.
- **Spotify keeps no audio on flash.** librespot ran with `--cache` and no size limit, so every track it played
  stayed on /data (126 MB of flash on the Invoke, about 37 MB free with all programs installed). An update stages
  the changed programs next to the old ones (about 30 MB when all three Go programs change, plus 8 MB reserve), and
  on the test speaker a single cached track was enough to make the update refuse. The service now passes
  `--disable-audio-cache` (credentials and volume stay cached) and removes audio cached by earlier versions at start.
  Cost if wrong: a track played again is fetched again; a speaker that has run low may need its cache cleared once
  by hand before it can take the update that brings this.
- **TLS handshake errors once per address and hour.** A browser that rejects the self-signed certificate retries
  several times a minute; each attempt wrote a line, and the 1 MiB log rolled over in about an hour, taking older
  messages with it (and writing to flash). The next line after the hour says how many were left out.

## sendspin-cpp-cli: build and versions

sendspin-go is marked "currently unmaintained" upstream and implements only the legacy protocol. sendspin-cpp-cli
(the reference C++ player on top of sendspin-cpp, the library ESPHome uses) implements the current spec including
Noise encryption, and writes to ALSA through alsa-lib itself. It replaced sendspin-go on the Invoke after a soak
with the same criteria as sendspin-go's soak 2 (4 h 30 min, four forced restarts, muted):

| | sendspin-go (soak 2) | sendspin-cli |
|---|---|---|
| Audio dropouts | 7 output stalls in 3 h 10 min without diagnostics (one every 25-30 min, 0.05-0.5 s each) | none: 0 "Lost sync", 0 underruns, 0 dropped audio |
| After a forced restart | client back 17-31 s after the kill, MA resumed by itself 4 of 4 | client back 2-25 s after the kill, MA resumed by itself 4 of 4 |
| Memory (RSS) | 12.7-13.5 MB | 3.7 MB, flat |
| Music Assistant log | transition-mode warning at each connect, one slow send | no warning or error for the player |
| Wi-Fi, SSH, HA entities | -48 to -52 dBm, 0 SSH failures, 0 unavailable | -48 to -50 dBm, 0 SSH failures, 0 unavailable |

- **The only player since January 2027; sendspin-go is gone** (9 MB on the flash, 9 MB more memory, unmaintained, errors when
  a station changes). sendspin-cli is built without mDNS, so afterpartyd looks for the server when `SENDSPIN_SERVER` is
  empty: `services/sendspin.sh` waits for `afterpartyd -find-sendspin` (`sendspin_find.go`). The address found is kept in
  `$D/sendspin-server`: it wins among several servers, and is used when three searches find nothing. Two minutes without a
  connection: afterpartyd searches again and restarts the player if the server is somewhere else. What sendspin-go left
  (`$D/sendspin`, `afterparty-sendspin/go`) goes with the first start after no version to go back to has the old player.
  The sections on sendspin-go below and above are history.
- **Service:** sendspin-cli keeps its keys in `$D/sendspin-cli` (new on every device, nothing of the
  trial), logs with `-f /proc/self/fd/2` (UTC timestamps; without a log file it would print the pairing token, a secret,
  to stdout and so into `log/sendspin.log`; through stderr the dmix filter of `alsa-quiet` still applies), runs at
  log level info, `--no-control`, `--release-device`, `--allow-unpaired`. Test `tests/sendspin_service_test.sh`.
- **Sendspin: ID, volume, start (sendspin-go):**
  - *ID:* the player took the address of the first interface that is up, by name: `p2p0` during setup, `wlan0` after the
    first restart, so Music Assistant kept a dead second player. The service now always passes the address of the
    Wi-Fi interface (`--client-id`). Speakers past their first restart already use that one; an ID stored in `player.yaml` is left alone.
  - *Volume:* `sendspin-volume-file.patch` keeps the volume in `$D/sendspin/volume` (written once the slider has
    been still for 2 s, and at exit), and sets it before the output opens. Mute is not kept: a restart clears it. The option comes as an environment variable, older players ignore it.
  - *Start:* opening the output took 4 to 7 s on the speaker. miniaudio (0.11, ALSA) asks for the full device info twice in
    `ma_device_init`, for a name and for a log line: 5 formats x 14 rates each. Each `plug` stage multiplies the cost of
    one such query by about 8, and `pcm.!default` was a `plug` on top of the source's `plug`. It is `empty` now, which passes
    through. Measured with the player's miniaudio, ALSA 1.1.0 and our chain under qemu (null output, `route` in
    place of `softvol`): 7.2 s before, 0.9 s after. The real opening is about 0.1 s of that; the rest would need a
    patch to miniaudio.
- **From sendspin-go: no second player if the new one comes late enough.** Music Assistant 2.11 keeps a client that left for 180 s
  (`CLIENT_CLEANUP_DELAY` in aiosendspin). A new client that connects earlier finds the place taken and gets a player of its
  own; later it takes over the old one's record (`_take_over_protocol_record`): same player, settings and Home Assistant
  entity. This works because sendspin-go's ID is the MAC address, which Music Assistant does not count as a UUID. So the
  first start after sendspin-go waits 200 s, once (`services/sendspin.sh`). Two entries already there: `players/remove` the *new*
  one while the old one is unavailable; the speaker reconnects, joins the old one and pairs again through Home Assistant
  (done on a speaker, 2.11.3). `players/merge` refuses, as both have a Sendspin output. The next point is about a client
  whose old ID was a UUID or another key.
- **A switch gives a second player in Music Assistant, once (merge by hand):** the client ID of sendspin-cli
  comes from its key, so it differs from the old client's. Music Assistant 2.11 tags every Sendspin protocol with
  the client ID as UUID, and a UUID that differs within one protocol domain rules a match out. The old protocol
  stays stored on the speaker's player while it is away, so the new client matches no player and becomes a second
  player with the same name (and a second Home Assistant device), also when it connects long after the old one left (seen on the
  test speaker after a 200 s wait). One-time fix in Music Assistant, over
  its API (a settings button for the first step does not exist):
  1. `players/unlink_protocol {"protocol_id": "<old Sendspin protocol id>"}`: the old protocol leaves the speaker's
     player and gets a player of its own (unavailable).
  2. `players/merge {"player_id": "<new Sendspin player>", "target_player": "<speaker's player>"}`: the new protocol
     joins the speaker's player; its settings and its Home Assistant entity stay. The second entity goes.
  3. `players/remove {"player_id": "<player from step 1>"}`.
  4. Step 1 resets the player's preferred output to `native`; set it to the new Sendspin protocol again
     (`config/players/save`, `preferred_output_protocol`).
  On the test speaker afterwards: one player, settings unchanged but the preferred output's protocol ID, Home
  Assistant entities as before. Upstream candidate for Music Assistant: a protocol of the same provider that is
  away is taken over by design (`_get_replaced_protocol_id`), but its stored UUID vetoes the newcomer first.

- **Build:** `tools/build-sendspin-cpp.sh` -> `build/sendspin-cpp/sendspin-cli` (stripped, about 1.6 MB). Sources
  are cloned on the host and checked out at the commits in `tools/sendspin-cpp.versions`; each tag must point to
  that commit, and the tags of the libraries must equal the ones sendspin-cpp's own `cmake/host.cmake` asks for
  (and the sendspin-cpp tag the one sendspin-cli's `CMakeLists.txt` asks for). CMake then runs with
  `FETCHCONTENT_FULLY_DISCONNECTED=ON` and every `FETCHCONTENT_SOURCE_DIR_*` set, so it downloads nothing. Built
  without mDNS, TUI, PortAudio, Pulse and PipeWire; the player connects out with `-s`. Two rebuilds gave the same
  binary (same md5).
- **Toolchain:** `tools/build-cross-gcc.sh` builds binutils 2.47 and gcc 14.4.0 (C, C++) as an
  `arm-linux-gnueabihf` cross compiler (ARMv7-A, VFPv3-D16, hard float, Thumb-2) into `build/cross-gcc`, inside the
  Xenial image plus its host g++ and m4 (`tools/docker/xenial-armhf-gcc.Dockerfile`). The sysroot is Xenial's armhf
  glibc 2.23 (the device's version) and its ALSA headers; gcc is configured with `--with-glibc-version=2.23`.
  Archives are fetched on the host and checked against the checksums in the versions file: gcc and binutils were
  verified with their GPG signatures (GNU keyring), gmp/mpfr/mpc against `contrib/prerequisites.sha512` of the gcc
  source, CMake 4.5.2 (official x86_64 binary) against Kitware's GPG-signed SHA-256 list. The versions used are
  written to `build/cross-gcc/VERSIONS` and `build/sendspin-cpp/toolchain.txt`; the script skips the build when
  the tool lines are unchanged.
- **No new libstdc++ on the device:** libstdc++ and libgcc are linked statically. The build stops unless the
  binary needs only glibc symbols up to 2.23 (newest now: GLIBC_2.17), no GLIBCXX/CXXABI symbols, and no libraries
  besides libc, libm, libpthread, libdl, librt, libasound. All 61 ALSA symbols it uses (ALSA_0.9, ALSA_0.9.0rc4)
  are exported by the device's own `libasound.so.2.0.0`; `--version` and `--help` run on the speaker.
- **-O2, not -O3:** with gcc 14.2 (native build), seven of sendspin-cli's format tests
  (`SupportedFormats.*`, `PinPreferredFormats.MovesOneEntryToTheFrontAndKeepsTheRest`) fail at upstream's
  Release `-O3`, also without our patches. The fault follows the test object: the product file
  `supported_formats.cpp` gives correct results at `-O3`, the test file compiled at `-O3` does not, and at `-O2`
  all pass. Reduced to 20 lines: `std::any_of` with a lambda comparing the four fields of a struct shaped like
  `AudioSupportedFormatObject` gives the wrong answer at -O3 with GCC 14.2 and the right one at -O2 and with
  Clang 19; UBSan stays silent, `-fno-tree-sra` or `-fno-ipa-modref` hides it. The device's cross gcc 14.4 (armhf)
  gets it right at -O3 (format tests and the reduced case pass under qemu), so it is fixed by 14.4 or specific to
  x86_64; -O2 stays regardless. So it looks like a compiler bug,
  to be reported upstream (sendspin-cpp-cli and GCC). The device build uses `-O2` so the same kind of code in the
  product is not exposed to it. The flags are given once (`REL_CFLAGS`, `REL_LDFLAGS` in `tools/build-sendspin-cpp.sh`) and enforced:
  every build writes the per-file compiler flags from CMake's `compile_commands.json` (`build/sendspin-cpp/
  flags.txt`); with `--tests` every product file that a test program also compiles must appear there with exactly
  the product's flags (sendspin-cli tests), or the same code flags `-O -f -m -g -std` (sendspin-cpp's own tests,
  which switch on all library features and so have other `-D`), and a product built with -O3/-Ofast is refused
  (`tools/sendspin-cpp-flags.sh`, test `tests/sendspin_cpp_flags_test.sh`). `tools/test-sendspin-cpp.sh` checks the
  same before qemu and that the test programs come from the same build as the binary. So the qemu run in CI tests
  the release flags, and the format tests see a change of them.
- **Patches** (`tools/patches`, all small and suitable for upstream): `sendspin-cpp-stop-reason.patch` gives
  `SendspinClient::stop()` an optional goodbye reason (default `shutdown`, valid for that stop only; test
  `ClientLifecycle.StopSendsTheGivenGoodbyeReason`). `sendspin-cli-goodbye-restart.patch` makes SIGTERM send
  `restart` and anything else `shutdown`, the same rule as the sendspin-go patch above (test
  `GoodbyeReason.SigtermRestartsOthersShutDown`). Both tests failed (did not compile) before the change.
  `sendspin-cli-native-rates.patch` (found in the speaker trial): the ALSA sink advertised every rate the `default`
  plug PCM accepts, so Music Assistant sent 44.1 kHz material as it is. alsa-lib's converter in the plug steps the
  ratio of the period sizes, not of the rates: a 235-frame period at 44.1 kHz on dmix's 256-frame period at 48 kHz
  consumes 44062.5 frames a second, 0.09% slow. The player kept seeing its audio fall behind and cut 5-8 ms out of
  the stream every few seconds ("Lost sync", always negative; 25 in the first 3.5 minutes). The sink now
  advertises the rates the device plays with resampling off (`snd_pcm_hw_params_set_rate_resample(..., 0)`), here
  only 48 kHz, and falls back to the converted rates only for a device with none of them; Music Assistant then
  resamples. Test `AlsaNativeRates.APlugOverAFixedRateAdvertisesOnlyThatRate` failed before (all eight rates);
  on the speaker: 0 "Lost sync" in the first five minutes, against 7 to 14 a minute before. A filter for the
  `snd_pcm_delay()` readings, which also run up to a period late through dmix, was tried first; it made no
  difference to the drift and was not needed once the rate was right, so it is not part of the build.
- **Tests run:** sendspin-cpp with the patch: 799 of 799. sendspin-cli with its patches, built at `-O2` and run
  through ctest as a normal user, as upstream CI does: all 683 pass. (As root the three `StateStore` tests that
  expect an unwritable directory fail, since root can write there.)
- **Versions: we follow upstream releases** (like Dropbear above). Every new sendspin-cli release is taken in
  through a pull request, built with our patches and tested; only then does it go into a release, and a speaker
  gets it only when its owner installs that release. The process runs on the repository, not on anyone's speaker:
  - *Check* (weekly, `.github/workflows/sendspin-cpp-update.yml`; by hand `tools/check-sendspin-cpp.sh`, exit 0
    current, 2 newer release, with a line `newer: <tag>`). It asks only for upstream's tags.
  - *Bump:* `tools/bump-sendspin-cpp.sh [<cli-tag>]` (default: newest release) first applies every patch of
    `tools/patches/sendspin-cpp.series`, in build order, to the new sources. If one no longer applies it prints
    `PATCH DOES NOT APPLY: tools/patches/<patch> against <repo> <tag>` with git's message, leaves the versions file
    alone and exits 3; the workflow then opens an issue instead of a pull request. Otherwise it rewrites the `src`
    lines (the sendspin-cli tag, the sendspin-cpp tag that release names, the libraries that sendspin-cpp release
    names, each with its commit as the checksum) and the `test` lines (googletest as sendspin-cli and sendspin-cpp
    name it), and the workflow opens a pull request. Run with the current tag it reproduces the file exactly. The
    `tool` lines (gcc, binutils, gmp, mpfr, mpc, cmake) stay changes by hand: new version and checksum together,
    after checking the GPG signature or signed checksum list as written at the top of the file.
    Pull requests opened with the default token start no workflows (GitHub's rule): give the update workflow a token
    with contents and pull-request write access as secret `SENDSPIN_UPDATE_TOKEN`, or close and reopen the pull
    request once. Test `tests/sendspin_cpp_bump_test.sh` (fake upstream repositories).
  - *CI when sendspin-cli's inputs change* (`.github/workflows/sendspin-cpp.yml`, path filter; on a release tag; by
    hand; locally `tools/ci-local.sh sendspin`; section "CI"), all inside the build containers of
    `tools/docker` (base images by digest) with the cross compiler built from checksummed sources: the device build
    (a patch that fails stops it with the same `PATCH DOES NOT APPLY` line); `tools/test-sendspin-cpp.sh`, which
    builds sendspin-cli's and sendspin-cpp's unit tests for armhf with the same compiler and patches and runs them
    under `qemu-arm` against the glibc 2.23 sysroot (qemu from the host, else from `tools/docker/qemu-user.Dockerfile`);
    and a reproducibility check (the builds of two machines must give the same SHA-256). The fork suite and the
    structure check run in `ci.yml`. Locally: sendspin-cli 681 of 681 (one test excluded: it expects `/`
    to belong to another user, and `qemu-arm -L` maps `/` to the sysroot), sendspin-cpp 799 of 799 and 6 of 6.
  - *Hardware soak before release* (release checklist): `tools/soak-sendspin.sh <ssh-target> [ssh options]` on any
    Invoke with the candidate installed and a long playlist playing over Sendspin, muted or quiet at the server.
    Default 4 hours with four forced restarts of sendspin-cli. Pass criteria, fixed before the run and checked by the
    script (`result.txt`, exit 0 only if all pass): **P1** no "Lost sync" or ALSA underrun outside the 150 s after
    a forced restart; **P2** after each forced restart the client is back within 60 s and playback within 180 s
    (the server resumes it); **P3** sendspin-cli never restarts on its own; **P4** the speaker answers SSH at every
    sample; **P5** playback runs in at least 99% of the samples outside the restart windows; **P6** RSS at the end
    at most 1 MiB above the value after 30 minutes. Lines with the pairing token or PSK are not copied off the
    speaker. Test of the evaluation: `tests/soak_sendspin_test.sh`.
  - *Release* (`.github/workflows/release.yml`, on a `v*` tag): runs `ci.yml` and `sendspin-cpp.yml` (the same jobs
    as on every push), builds the packages and creates a draft release without `.sig` files. CI never holds the signing key (section
    "No signing in CI"): the packages are signed offline where the key is (`tools/sign-release.sh --key <key>
    dist/afterparty-*.tar.gz`, test `tests/sign_release_test.sh`), uploaded (`gh release upload`) and published.
  - *Speakers update only when their owner chooses.* A speaker takes packages only signed with its `UPDATE_PUBKEY`
    (set at install with `install.sh --update-key`), and nothing installs by itself: the web interface offers a
    newer release, the owner starts it (or uses `install.sh` / `scripts/rollout.sh`). To follow this fork's
    releases, point the speaker's release address at the fork (`PUT /api/settings/update {"url":
    "https://api.github.com/repos/<owner>/<fork>/releases/latest"}`, e.g. through `scripts/configure.sh`); without
    it the speaker asks upstream, whose releases its key refuses. `UPDATE_CHECK="off"` stops even the check. A beta
    channel is not built; a pre-release on GitHub is not returned by `releases/latest`, so it reaches only speakers
    updated by hand.
- **Pairing through Home Assistant (ESPHome API 1.15):** the speaker now reports API 1.15 and answers
  `DeviceCapabilitiesRequest` (voice assistant flags as in the device info, plus the Sendspin capability
  `PAIRING_TOKEN` with sendspin-cli's client ID) and `SendspinPairingTokenRequest` (status and token). Home
  Assistant 2026.12 (`esphome/sendspin.py`) then announces the client ID to Music Assistant, whose
  `hass_auto_pair` asks for the token and pairs the unpaired client without approval. afterpartyd gets both
  values from sendspin-cli over its control socket (`status-kv`, `pair-token`; `/run/sendspin-cli`, mode 0700,
  so only root reaches it); the ESPHome API is Noise-only, so the token never travels in clear, and it is never
  logged. Offered only while the Sendspin service is on; otherwise the status is "disabled". While sendspin-cli is not up the client ID is empty
  and the token "not ready"; Home Assistant asks again with backoff. Tests `TestCapabilitiesAndPairingToken`,
  `TestESPHomeSendspinPairing`, `TestESPHomeSendspinNotRunning` and the aioesphomeapi run
  (`tests/esphome/device_client.py`) failed before. `--allow-unpaired` stays the default (servers without Home
  Assistant); `SENDSPIN_UNPAIRED="off"` in the config drops it, so only a paired server plays. Tested on the
  speaker: without the option Music Assistant, paired through Home Assistant, connected as "paired" and streamed;
  the line "Provisioned Sendspin Pairing PSK" in the log shows only the PSK's public ID. The CLI's
  own server port (8928) stays closed in the on-device firewall; with `-s` it is not needed. The first device
  install showed that sendspin-cli wants the subcommand before `--control-socket`; the fakes had hidden it
  (`TestSendspinCtlArgs` failed before the fix).

## Sendspin volume is the speaker's volume

- **Default since December 2026, then with both players.** It was an option for sendspin-cli only. Speakers without a fixed
  `SENDSPIN_SERVER` run sendspin-go, so Music Assistant showed 100 % whatever the speaker played at, and its slider was a second
  volume on top. `tools/patches/sendspin-external-volume.patch` gives sendspin-go the same `--external-volume` and a control
  socket with sendspin-cli's words (`status-kv`, `player-vol`, `player-mute`), in `/run/sendspin-player`, root only. An older
  player ignores the settings (environment variables) and keeps its own volume. The remembered volume (I14) is now only the
  first value after a start, until afterpartyd reports the real one.
- **The same socket brings title and artist and takes `play` and `pause`.** Pause and stop from Home Assistant really pause Music
  Assistant (its whole group, as there), and so does the sleep timer: muted only, it played on all night, and new music chosen in
  the morning stayed silent (no new stream starts). With a player that cannot pause it is muted; muted by a pause or the sleep timer, a source comes back only when it starts anew, not when the source that took over ends.
- **DLNA and Snapcast use the same link** (`remote_volume.go`). gmediarender only remembers volume and mute
  (`tools/patches/gmrender-external-volume.patch`) and afterpartyd reads and sets them over UPnP once a second; a value of our own
  read back is not taken for a new wish. snapclient runs `bin/snapcast-volume` on each change (`--mixer script`), and the
  speaker's level goes to the server's control port, 1705. Is that closed, the slider is followed in steps. A single jump to
  100 there is a server that lost its settings, not a slider, and is refused. Tried against a real gmediarender and a
  real snapserver, both on a computer, not yet on a speaker.
- **Spotify's and AirPlay's sliders are followed proportionally** (`followSlider`): the app never learns the speaker's level, and its value taken
  as it is could jump from 20 to 94 on one step down. Upwards at most twice the slider's step.
- **No jump when music starts:** Music Assistant (2.11) treats Sendspin, AirPlay and DLNA of one speaker as one player and, when it
  starts over Sendspin, first sends the level it knows from another of them, 100 for DLNA. While Sendspin is not heard, a level
  above 25 that is more than 20 above the speaker's is refused and the real one reported. On connect it sends nothing (read
  in Music Assistant 2.11.2 and aiosendspin 14.0.2). With DLNA, AirPlay and Cast all off there is no other level, so the guard
  is off: it only got in the way of the owner's slider. It stays for 10 minutes after the last of them was switched off, because
  Music Assistant notices only after up to 90 s that DLNA is gone. A level the server itself had lowered may come back for 10
  minutes (60, 20, 60).
- **Mute from Music Assistant** can carry volume 0; only the mute is taken over, or the speaker would stay at 0 afterwards.

- **Why:** with Cast on, Music Assistant controlled the speaker's player volume through Chromecast, i.e. the speaker's
  own volume, and left sendspin-cli's software gain at its default of 100. With Cast off, Music Assistant's volume
  and mute control (`native`) fell to the Sendspin protocol: the same slider became sendspin-cli's software gain on
  top of the speaker's volume (37 % gain on a speaker set to 37: about 8.6 dB quieter), the knob was no longer seen
  by Music Assistant, and the gain was stored in sendspin-cli's state file. Found on the speaker, Cast turned back on.
- **As built:** first `SENDSPIN_VOLUME="speaker"` in the config, now the default. `services/sendspin.sh`
  starts sendspin-cli with `--external-volume` (`tools/patches/sendspin-cli-external-volume.patch`): the sink
  plays at full gain, unmuted, for good; what the server sets is recorded as the player's level and shown in
  `status-kv` (`player_volume_source=server`), and `player-vol`/`player-mute` publish a level to the server without
  touching the gain. The level is remembered under its own keys (`external_volume`, `external_muted`); a gain below
  100 (or a stored mute) found at start is reset to 100 and logged, so neither this run nor a later one without the
  flag plays quieter than the speaker is set. afterpartyd (`sendspin_volume.go`) compares sendspin-cli's level and
  the speaker's every 500 ms over the control socket (one request per connection, no process started): a new level
  from the server is set on the speaker (volume through audio-ui like Home Assistant's, mute as the native mute),
  and a change on the speaker (knob, Home Assistant, voice) or a level the server did not set (sendspin-cli just
  restarted) is reported with `player-vol`/`player-mute`. afterpartyd only does this while sendspin-cli reports
  `player_volume_external=1` in `status-kv`: the option takes effect when the Sendspin service restarts (the
  interface says a restart is needed), and until then sendspin-cli's level is still its gain. Found on the speaker:
  before this check, setting the option without the restart made afterpartyd report the speaker's 37 to the old
  sendspin-cli, which stored it as a gain of 37 (the guard reset it to 100 at the restart). Test
  `TestSendspinVolumeOnlyWithAnExternalPlayer` (and `StatusKv` with the new key) did not compile before. While the speaker has not yet confirmed a level from the
  server (up to 3 s), nothing is sent back, so the two sides do not fight. Muted, the speaker's volume service
  reports volume 0; that is not a level: only the mute goes to the server, with the last unmuted level kept, so a
  0 can never come back as a real volume (unmuting from Home Assistant, Music Assistant or after a restart returns
  to the level from before; test `TestSendspinVolumeMuteIsNotZero` sent `player-vol 0` before). audio-ui reports a
  mute as two events, volume 0 first and the mute after it (an unmute the other way round), so the bridge could
  catch an unmuted 0 in between: seen on the speaker, a mute from Home Assistant reached Music Assistant as "0,
  muted", and an unmute from Music Assistant would then have set the speaker to 0. An unmuted 0 after a level above
  0 now only counts once it has held for 1.5 s (the knob turned fully down still reaches the server, that much
  later). Test `TestSendspinVolumeZeroBeforeMuteIsNotALevel` sent `player-vol 0` before.
- **Tests that failed before:** sendspin-cli `PlayerListener.AnExternalVolumeRecordsAServerLevelButKeepsTheGainAtFull`,
  `PlayerListener.AnExternalVolumePublishesALocalLevelWithoutApplyingIt`,
  `StateStore.PinningTheGainResetsALowerStoredVolumeAndMute`, `StateStore.RemembersTheExternalLevelApartFromTheGain`,
  `ParseOptions.ExternalVolumeIsOffUnlessAsked`, `ParseOptions.ExternalVolumeContradictsFixedVolumeAndAMixer` (did
  not compile); afterpartyd `TestSendspinVolumeKnobToServer` (knob -> server), `TestSendspinVolumeServerToSpeaker`,
  `TestSendspinVolumeDeviceWinsAfterRestart`, `TestSendspinVolumeEnabled`, `TestSendspinCtlSocket`; the service check
  "Vorgabe: Lautstärke des Geräts". The option bitmask of sendspin-cli's parser was full (32 options),
  so it is 64 bits wide now.

## No Sendspin pairing token in any log

- **Found on the speaker:** `log/sendspin.log` held seven start-up lines with the pairing token in clear (a
  lasting secret: whoever has it pairs a server without confirmation). They came from earlier starts of
  sendspin-cli without `-f`: unpaired, it then prints the token with its start-up notice, and the service's output
  is the log. The token on that speaker was rotated afterwards.
- **Fix, in layers:** `sendspin-cli-no-token-in-log.patch` drops that branch, so sendspin-cli only points to
  `sendspin-cli pair-token`, with or without `-f` (checked on a host build: no token in the output).
  `bin/alsa-quiet` replaces any line holding a token-shaped value (`SP:` and at least 32 letters or digits: today
  a version digit and RFC 4648 base32, but the lines on the speaker came from an earlier build with another
  alphabet, digits 0-9 included, so the pattern is no narrower) with a notice, and with `-a` (used by `services/sendspin.sh` for both players) the standard output
  goes through the same filter. afterpartyd sends all of its log output through `redactingWriter`
  (`log_redact.go`), which turns a token into `SP:<redacted>`. An update (`apply-update.sh`) removes lines with a
  token from `log/*.log`, `log/*.log.1`, `hook.log` and its rotation, and notes how many it removed.
- **Tests that failed before:** `TestLogRedactsPairingTokens` (did not compile), `tests/alsa_quiet_test.sh` (token
  on stderr and, with `-a`, on stdout), `tests/sendspin_service_test.sh` "kein Pairing-Token im Protokoll" for
  sendspin-cli and sendspin-go, `tests/apply_update_test.sh` "Pairing-Token aus alten Protokollen entfernt". The first release matched only
  base32 and missed the lines on the speaker (found by counting after the update); the tests now include a token
  in the older alphabet and failed with the narrow pattern.

## Unchanged programs stay unchanged in an update

- **Found when installing the Sendspin volume release:** the speaker refused it, "not enough space on /data" (needs
  sendspin-cli's 2 MB plus 8 MB reserve, 9 MB left). An update stages only the files that differ from the
  installed ones (`update_stage.go`), but castrecv and btagent differed in every release although their sources had
  not changed: Go writes the commit into the program (`vcs.revision`). So each update re-staged about 15 MB more
  than needed, on a /data with about 39 MB free once the update is installed.
- **Fix:** `tools/build-castrecv.sh` and `tools/build-btagent.sh` build with `-buildvcs=false` (afterpartyd carries
  its version anyway, `-X main.version`). Test `tests/build_reproducible_test.sh` (builds both, makes an empty
  commit, builds again, compares) failed before for both.
- **Transition:** the installed programs still carry their commit, so the first release with stamp-free builds
  stages them once more. The release with the Sendspin volume option shipped castrecv and btagent built at the
  installed release's commit instead (same sources, byte-identical to the installed files, so not staged); the
  switch to the stamp-free builds comes with a release that does not also replace sendspin-cli.

## Bluetooth: switch and a stock-like pairing button

What the stock software does, read from the Invoke's own programs (`mcu-interface`, `audio-ui`, `bluetooth`
service; strings and disassembly, nothing run): the buttons are not Linux input devices. `mcu-interface` reads
the front-panel MCU and publishes `com.harman.test.inputEvent` on the WAMP router; the MCU itself decides short
versus long. Codes: 2 = Bluetooth short press, 3 = Bluetooth long press, 10 = Bluetooth and microphone held
together. `audio-ui` answers a short press by state: normal -> open pairing, pairing -> cancel, an alert playing ->
stop the alert, Wi-Fi setup -> a voice prompt. Opening pairing stops auto-reconnect, sets the name, disconnects the
connected device, makes the adapter discoverable and connectable for 5 minutes (300000 ms); cancel or timeout
leaves it connectable only; a connection ends the window. Feedback: ring pattern `L_302_d_wifisetup` (looped),
rear LED slow blink, `S_307_d_btpairing.wav`; connected: `L_402b_o_apconnected` once, rear LED steady,
`S_308_d_btconnected.wav`. Only the last device's address is stored (setting 171); there is no on/off setting,
stock turns Bluetooth off only during update checks and in demo mode.

- **Switch "Bluetooth" in Home Assistant (ESPHome) and the web interface.** Both go through one path
  (`setServiceGroup`, `src/afterpartyd/bluetooth.go`): write `SERVICE_BLUETOOTH` to the config (it survives a
  reboot) and wake the hook (SIGUSR1), which starts or stops the Bluetooth services and sets the rfkill block at
  once instead of within 30 s. Before the web change the hook noticed only on its next pass. The switch exists
  only where Bluetooth services are installed. Turning it off while the window is open closes the window and
  stops the ring first. Off means the button does nothing: btagent is not running, and afterpartyd refuses to
  open pairing from the web, Home Assistant or a button action ("Bluetooth is off"). Tests
  `TestBluetoothSwitch`, `TestBluetoothSwitchNeedsTheGroup` failed before.
- **Short press like stock.** Window 5 minutes (was 2); opening disconnects a connected phone (not a Bluetooth
  speaker used as output); a second press cancels; a device that connects (new pairing, or one not paired or
  connected when the window opened) closes the window 5 s later. Feedback: btagent sends `bt_pairing` (repeat),
  `bt_connected` and `bt_closed`; afterpartyd plays the stock ring patterns and the stock sounds through the
  announcement path (ducking the music like any announcement), and turns the ring off on `bt_closed`. Not done:
  the rear LED (driven by the MCU through `mcu-interface`, no call found that afterpartyd can make safely) and
  stopping auto-reconnect of other trusted phones during the window. btagent closes an open window when it is
  stopped (SIGTERM). Tests `TestPairingWindowLikeStock`, `TestPairingWindowClosesOnConnect`, `TestPairingAlways`,
  `TestPairingStopClosesTheWindow` (src/btagent) and `TestBluetoothCues` failed before.
- **A sound when the second press cancels.** Stock `audio-ui` has none: its state table maps `bluetooth:pairing`
  to `L_302_d_wifisetup` + `S_307_d_btpairing` and `bluetooth:connected` to `L_402b_o_apconnected` +
  `S_308_d_btconnected`, and has no entry for cancel (the button action is `bluetooth-cancel`). Ruling: btagent
  sends `bt_cancelled` when a user closes the window (second press, or closing it in the web interface or Home
  Assistant); afterpartyd turns the ring off and plays
  `S_304_d_exitwifisetup.wav`, the stock sound for leaving Wi-Fi setup. Why that one: the stock pairing sound is the
  Wi-Fi setup sound (S_302 and S_307 correlate 0.89, same pitch contour) and pairing also borrows its ring
  pattern, so the exit sound of that mode is the matching "ended" (0.5 s, quieter, same motif). Expiry and Bluetooth
  off still send `bt_closed` (ring off, silent); a connect keeps `S_308`. Cost if wrong: one map entry. Tests
  `TestPairingCancelIsNotATimeout` (src/btagent) and `TestBluetoothCancelCue` failed before.
- **Long press: deferred, not wired.** Findings to start the check from: `mcu-interface` maps code 3 to the event
  name `bluetooth-long` and, only when its bug-report flag (`Set_Flag`) is set, calls `send-bugreport` with
  `BT_LONG_PRESS`; otherwise it writes a log line and publishes nothing. Code 10 (Bluetooth plus microphone held)
  is the factory combination. So a long press is not visible to afterpartyd today. Options for the check:
  (1) see whether `com.harman.test.inputEvent` carries `bluetooth-long` when the flag is set, and whether setting
  it has other effects (bug reports leaving the device would be one, and must stay off); (2) time it ourselves
  from short-press events, which the MCU does not send while held, so probably not possible; (3) read code 3 from
  the MCU directly, which means replacing what `mcu-interface` does, too risky for a button.

## Updates from Home Assistant, modelled on TECHO5

Read first (web, read-only): TECHO5 (Echo Show 5 firmware, a Go daemon speaking the ESPHome API like
afterpartyd, `echod/internal/update/*`, `feature/firmware/*`, `tools/release.ps1`). What it does: one signed
manifest per channel as a plain release asset (stable = `releases/latest/download/manifest.json`, dev = a rolling
prerelease tagged `dev`, moved only forward); ed25519 signature `manifest.json.sig` over the exact bytes, key built
into the firmware, signing never in CI; sha256 and size per file; checks 5 minutes after start, every 24 hours, on
Home Assistant connect, channel change and button; auto-install off by default, when on 02:00-05:00 local, once a
night, never while playing or ringing, skipping a release it rolled back from; trial boot with commit after 5
minutes, otherwise rollback; outcomes in a text sensor (`installed v1.6.84`, `installing X failed: ...`, `rolled
back from X`). Asset URLs, not the REST API, because the API allows 60 unauthenticated requests an hour.

What the fork has today: afterpartyd asks the GitHub API (`releases/latest`), the package's `.sig` is Ed25519 over
version, target and SHA-256 and checked against `UPDATE_PUBKEY`, no downgrade, apply-update.sh keeps `.prev`, the
hook watches the services for 10 minutes and rolls back, "Roll back" in the web interface. Nothing installs by
itself. The equivalent, keeping all of that:

- **Manifest per channel**, release assets `manifest.json` and `manifest.json.sig` (stable: `releases/latest/
  download/`, beta: `releases/download/beta/`, a rolling prerelease). Fields: `version`, `title`, `notes`
  (Markdown, the release body), `release_url`, `packages{<target>: {url, sha256, size, sig}}` with the existing
  per-package signature inside. The manifest is signed with the same key (`UPDATE_PUBKEY`, a new `relsign
  manifest` mode); the speaker checks the manifest signature, then, as today, the package signature and hash. A
  speaker with no `UPDATE_PUBKEY` still offers nothing. The old API path stays for speakers configured with a
  custom release address.
- **Checks**: 5 minutes after start, every 24 hours, on Home Assistant connect, on channel change and on the
  button; a failed check keeps the last offer. Manifest at most 64 KB, 10 s timeout, HTTPS only (no redirect to
  http), no fetch before the clock is set (year at least 2025). `UPDATE_CHECK="off"` still stops all of it.
- **Entities (ESPHome)**: update entity `firmware` (installed and latest version, title "Afterparty (<channel>)",
  release notes and URL, progress while downloading; Install = the existing install path); select
  `update_channel` (stable, beta); button `check_for_updates`; switch `install_updates_automatically` (default
  off); text sensor `update_status`. Needs the ESPHome update messages (ListEntitiesUpdateResponse,
  UpdateStateResponse, UpdateCommandRequest) in src/esphomeapi, tested against aioesphomeapi like the others.
  Settings `UPDATE_CHANNEL` and `UPDATE_AUTO` in the config, also in the web interface.
- **Auto-install** (only when switched on): 02:00-05:00 local, at most once a night, not while any source plays,
  an alarm or timer rings, the voice assistant or an announcement is active, or an update is still on watch; never
  a version it rolled back from (installing it by hand still works); only newer versions. Local time zone of the
  speaker; until the clock is confirmed (the daemon's own SNTP measurement within 2 s), the install waits and tries
  again later in the window (as built: a failed measurement is repeated after a minute, and the name lookup has
  its own 10 s limit, because the first lookup after a service restart took about 6 s on the speaker and the
  night was skipped as "clock not synced").
- **Silent at night** (an auto-install must wake no one): download, install, restart and the 10-minute watch make
  no sound and show no ring animation (no start chime, no "ready" or update sound, no announcement; ring off or
  the dimmest standby). Checked on a speaker with a forced auto-install at a test time, recording every sound and
  light; anything that cannot be silenced (a sound of the stock software at start) is reported before auto-install
  ships.
- **Jitter**: the 24-hour check and the night install each get a random offset (up to 60 minutes), so many
  speakers do not ask GitHub at the same moment.
- **Failure**: the existing 10-minute watch and rollback stay. `update_status` reports `installed <v>`,
  `installing <v> failed: <reason>` (download, signature, space, apply), `rolled back from <v>: <reason>`, `check
  failed: <reason>`; the web interface shows the same.
- **release.yml**: builds the packages and a draft release; it never signs (section "No signing in CI"). Packages
  and `manifest.json` are signed offline where the key is (`tools/sign-release.sh`, also for the manifest), then
  uploaded and published. A plain `vX.Y.Z` tag is a normal release (becomes `latest`, stable) and moves `beta`
  forward too; a tag with a suffix (`-beta.N`) is a prerelease and only updates the rolling `beta` release. Moving
  `beta` never goes backwards.
- Not copied: A/B slots (the Invoke has none; `.prev` plus the watch does that job), the rolled-back event entity
  (the status sensor carries the same), manifest expiry (TECHO5 has the field but does not use it; can follow).

**As built** (the design above, with these differences):

- Code: `src/relsign/release/channel.go` (manifest format, signature over header plus bytes, channel name
  inside the signed bytes, so a stable manifest cannot pass as beta), `relsign manifest|sign-manifest|
  verify-manifest|newer`; `src/afterpartyd/update_channel.go` (fetch and check), `update_auto.go` (schedule,
  status), `update_night.go` (night window, busy and skip rules), `esphome_update.go` (entities);
  `tools/make-channel.sh`, `tools/publish-beta.sh`, the release workflow.
- Settings live in the settings file (`update.channel`, `update.auto`, `update.autoWindow`, default
  `02:00-05:00`), not in the config: Home Assistant and the web interface change them at run time, like the other
  settings, and `UPDATE_CHECK="off"` in the config still switches all of it off.
- Beta versions are `git describe` builds (`v1.0.4-104-g1a2b3c4`), started by hand (workflow_dispatch), not
  `-beta.N` tags: the version comparison on the speaker already orders those, and no second version grammar is
  needed. A stable tag moves beta forward to itself unless beta is already ahead.
- Release address: the default (GitHub API address of the project) becomes the asset URLs above. A custom
  `https://` address ending in `/` is a mirror with `<channel>/manifest.json` under it; `file:///data/afterparty/
  updates/` is allowed for a mirror on the speaker itself (used for the forced night test). Other custom addresses
  keep the old API path.
- The night offset is random per night, at most 60 minutes and at most the window minus 30 minutes.
- **Stock software restart**: apply-update.sh restarts the stock software (podium) when `podium.conf` changes,
  which the stock software does audibly. A night install refuses such an update after staging (status: `<v>
  changes podium.conf, which restarts the stock software: install it by hand`) and does not retry it at night; a
  manual install (Home Assistant, web interface) still installs it. A rollback now restarts the stock software only
  when the restored `podium.conf` differs from the current one (before: always), so a night rollback of an update
  that left `podium.conf` alone stays as quiet as the install. The version rolled back from is written to
  `update-heldback`, and the night install skips it.
- **Restart after an update cannot be stopped by an optional step.** On the speaker a manual install of an
  update that changed `podium.conf` stopped the hook and all services and then ended: the quiet restart looks
  for the start sound in logcat, after hours of uptime the buffer no longer held one, `grep` found nothing, and
  `set -e` in apply-update.sh ended the script before podium, the hook and the services were started again
  (the watchdog would have restarted the speaker 85 s later). A missing hook pid file had the same effect. As
  built: the logcat lookup cannot fail; the quiet restart, stopping and starting podium and writing the log
  only log a failure and go on; the deadline of the quiet overlay is written before anything is mounted. A trap
  covers the rest by phase: if anything fails after hook and services were stopped, `boot.sh init` still runs;
  if applying fails after files were replaced, the previous version is put back (recorded as a rollback, the
  version is held back from night installs) and the services start; a rollback restores every file it can,
  logs the ones it cannot (`not restored: <file>`) and starts the services. If applying fails while the old
  files are only being saved, nothing has changed and the log says so. Test `tests/update_restart_test.sh`
  (all 12 checks failed before).

## Code and device review fixes (batch 1)

A whole-code and live-device review found, among others, that the vendor's start script resets `/data` to 0777
(no sticky bit) on every boot. `/data` holds the root boot chain: dnsmasq reads `/data/dnsmasq.conf` as root and
starts `/data/afterparty/boot.sh` from it. Any non-root program (dnsmasq's DNS part, dhcpcd, mdnsd: old parsers
that take network input) could rename those away and put its own in their place.

### Rulings (decision, why, cost if wrong)

- **`/data` stays 1777, re-applied on every boot and every pass.** `boot.sh` sets it before anything else (and
  `/data/misc`, `/data/crash`, `/data/misc/bluedroid`), the hook again on every 30 s pass. Not 0755: dhcpcd runs
  as `dhcp` and creates its nameserver files in `/data`, and must still be able to after a factory reset. Sticky
  means only the owner (or root) may rename or delete an entry. Cost: the vendor crash uploader could no longer
  delete root's dumps in `/data/crash`; its upload is trimmed anyway. The ~7 s between the vendor script and
  `boot.sh` cannot be reached from firmware, and a non-root foothold does not survive a reboot.
- **`protected_symlinks` and `protected_hardlinks` always on**, set first in `boot.sh` and on every pass, no longer
  only with `HARDEN_SYSCTL`; switching that setting off leaves them on. Root no longer follows a symlink someone
  else planted in `/data` or `/run`.
- **The nameserver copies for dnsmasq refuse a symlink or a foreign file.** Before, a symlink in place of the
  vendor's `dnsmasq-resolv.conf` made root copy its target (a key or `config`) to a readable place, and a
  replaced `/data/afterparty-dns` let root write through a symlink into `config`, which root sources. Now the
  source must be a real file owned by root or `dhcp`, and the copy directory must be a real directory owned by
  root; anything else is moved aside and logged (see below). `dnsmasq.conf` is rewritten through a
  temporary file with a random name.
- **Files whose content the hook trusts live in `/run/afterparty` (root only, 0700)**: the stub that replaces
  the vendor sshd (init would run a planted one as root), the fallback host key and the dnsmasq probe results.
- **The boot chain is checked on every pass**: `/data/dnsmasq.conf`, `/data/afterparty`, `/data/afterparty-dns`
  and `/data/misc/dns` must be root-owned and not symlinks; otherwise `ERROR: boot chain: ...`, once per boot.
  Logged, not repaired: a changed boot chain needs a person to look.
- **No permission change through a path someone else could swap.** A first version checked "not a symlink" and
  then ran `chmod 1777 <path>`; between the two, a non-root program could replace the directory with a symlink and
  root would make its target (`/etc`, `/data/afterparty`) world-writable. As built: `/data` itself first (its
  symlink lives in `/`, which only root may change); then each subdirectory, parents before children, by `cd -P`
  into it, checking that the real path is the expected one and that it and its parent belong to root, then
  `chmod 1777 .`, which acts on exactly the directory checked. A symlink or foreign directory is not touched: the
  hook renames it into a new root-only `.afterparty-refused.*` directory beside it (a rename on the same file
  system, nothing followed or copied), logs it and creates a fresh directory. `boot.sh` does the same checks and
  leaves anything odd to the hook. The nameserver copy checks the file it actually opened (owner root or `dhcp`,
  one name only, the same file the path itself names), so a symlink or hard link swapped in between is refused.
  The hook's pid file is written to a new random file and renamed into place, and `boot.sh` trusts it only if
  root owns it. Remaining fixed names in `/run` (service state files, the firewall rule cache) are root-owned
  once written and protected by the sticky bit and `protected_symlinks`; moving them under `/run/afterparty` is
  part of the later `/run` clean-up.
- Tests: `tests/lockdown_test.sh` (16 new checks, 2 changed for the new stub path; all failed before). The swap
  checks use a stand-in `stat` that replaces the directory with a symlink in the middle of the check; a plain
  check-then-chmod fails them.

- **The firewall comes first at boot.** Measured on the speaker: the address exists from about 18 s after power-on,
  the hook started at 19.8 s and set the chain at about 28 s; the vendor rules leave INPUT open, so everything
  listened openly for about 9 s on every boot. A connection opened then (the root LUCI service on 7777, the
  restarted WAMP service on 9998/9999) also survived afterwards, because the chain let ESTABLISHED traffic through
  before any port rule. As built: `boot.sh` runs `hook.sh --firewall` synchronously, right after stopping adbd and
  the vendor sshd and before `migrate.sh` and the hook: the same chain the hook keeps on every pass, now from
  about 20 s. The vendor ports (`TARGET_FW_CLOSE`: 5555, 7777, 9998, 9999) are dropped for non-loopback traffic
  before the ESTABLISHED rule, unless the chain opens one of them itself (`ports.local`); the vendor services talk to
  each other over loopback, which stays first. A chain that cannot be built completely (one `iptables -A` fails) is
  never hooked in: the previous state stays, `ERROR: firewall rule failed (...)` is logged and the next pass tries
  again; before, a half-built chain with `DROP` at the end could lock SSH out until the rules changed. Remaining:
  about 1 s between DHCP and `boot.sh`, which firmware cannot reach (there is no earlier hook). Tests:
  `tests/lockdown_test.sh` (vendor ports before ESTABLISHED, `--firewall` sets the chain without starting a hook,
  a failed rule leaves the chain unhooked, `boot.sh` order; all failed before).
- **A timer that ends during a restart still rings.** At start the daemon deleted every timer whose end had passed,
  and a stored timer whose end has passed is one that never rang (it is removed when it rings), so a cooking timer
  that ended while the daemon restarted stayed silent. Now a timer that ended at most 15 minutes ago rings on the
  first tick (`Timer "x" ended during a restart (…), ringing late`); an older one is removed, logged as not rung and
  reported as a timer event `missed`, rather than ringing at an odd hour. Home Assistant does not re-deliver a timer
  to a device that was away, so the speaker's own copy is the only one left. Test: `TestTimerEndedDuringRestart`
  (failed before).
- **A timer never silences an alarm.** Alarm and timer tones share one player. A timer that finished while a tone
  alarm rang replaced the alarm tone and stopped itself after 60 s: silence, while Home Assistant still showed the
  alarm as ringing; with a stream alarm the timer was cut off after a second and already deleted. Now a timer that
  ends while an alarm rings waits (logged once) and rings as soon as the alarm is stopped or snoozed. A separate
  player for timers would let both sound at once, but every place that asks the player whether a timer rings (stop,
  dismiss, ring light, Home Assistant state, update busy check) would have to change; waiting keeps the change in
  the scheduler. Test: `TestTimerNeverSilencesAlarm` (failed before).
- **Alarms survive a restart of the daemon.** Which alarm minute already fired, and a ringing or snoozed alarm,
  were kept in memory only: a snoozed alarm never came back after a restart, a ringing one ended if the daemon came
  back after its minute, an alarm whose minute fell entirely into a restart (a reboot, a crash loop, a rollback)
  never rang, and a restart inside the alarm minute rang an alarm again that someone had just stopped. Now
  `alarm-state.json` beside the settings holds the fired minutes and the running alarm; it is written only when an
  alarm rings, is snoozed or stops, so the flash sees a few writes a day. The time of the last scheduler tick goes
  to `/run/afterparty/alarm.tick` every 5 s (memory, root only). At start, before the first tick: a ringing alarm
  rings on (its maximum duration still counts from the first ring) if it started at most 10 minutes ago or within
  its maximum duration; a snoozed one stays snoozed, or rings at once if its snooze ended at most 10 minutes ago;
  an alarm minute after the last tick that did not fire rings if it is at most 10 minutes late. Anything later is
  logged as not rung (`... not rung, too late`), never rung at an odd time. After a reboot there is no tick file,
  and the device's start time minus 2 minutes stands in for the last tick. The first start after installing this
  version knows no fired minutes, so it makes nothing up. Tests: `TestAlarmMissedDuringRestart`,
  `TestAlarmSnoozeSurvivesRestart`, `TestAlarmRingingSurvivesRestart`, `TestStoppedAlarmNotReRungAfterRestart`
  (all failed before).
- **An unreadable settings file never silently costs the alarms.** Any read or parse error used to start with
  defaults (no alarms, setup wizard, no Home Assistant link), and the first save wrote them over the file. Even
  valid JSON with one field of the wrong type did that, which a rollback to an older version could cause. Now an
  unreadable file is kept as `afterpartyd.json.bad`, the last good copy `afterpartyd.json.prev` takes over, and
  both are logged; only with no good copy does the daemon start with defaults (`ERROR: Settings: no good copy`). A
  wrong field type costs only that field (logged). The copy is written at every good start and after a save at most
  every 10 minutes, to spare the flash. No fsync was added: a file torn by a power loss is now caught by the same
  fallback. Tests: `TestSettingsUnreadableKeepsAlarms`, `TestSettingsWrongFieldTypeKeepsTheRest`,
  `TestSettingsPrevFollowsSaves` (all failed before).
- **Microphone device names: an allow-list instead of a blacklist.** `/api/audio/level?dev=` handed any name without
  spaces or shell characters to `arecord -D`. ALSA names are a configuration language: `file:/path` truncated a
  file as root and `tee:afterparty_mic,<file>,wav` recorded the room into a file that `/api/diag` then returned,
  with a read key, and even while the microphone was muted (the voice capture is off then, so the route records
  itself). Now only `afterparty_mic`, `default`, the devices `/api/audio/inputs` lists and plain card numbers (`hw:`,
  `plughw:`, `dsnoop:` with card and optional device) are accepted, for the level and for `voice.mic`. The route is
  session only and refuses while the microphone is muted. Plain card numbers stay allowed so a saved USB
  microphone that is unplugged does not block saving other voice settings; they can only open a kernel device.
  Tests: `TestMicAllowList`, `TestMicLevelRefused`, the route table in `routes_test.go` (all failed before).
- **Network media decoders run without root when configured, like Cast.** GStreamer 1.10 (qtdemux, id3, flac, ogg,
  mad and an old libav) decoded radio, podcasts, alarm streams, announcements from Home Assistant and uploaded sounds
  as root, and sendspin-cli parsed audio and control data from the network as root. `MEDIA_UID` runs every
  `gst-launch` of the daemon as that number (own group, no supplementary groups); `SENDSPIN_UID` runs sendspin-cli
  so, through `afterpartyd -run-as` (the speaker has neither `su` nor `chpst`; the program keeps its PID, and
  `no_new_privs` is set). `/data/afterparty` stays root only: both get a readable copy of the audio chain in
  `/run` (`bin/chain-copy`, renewed after a change of the output), sendspin-cli also a copy of its program, and its
  keys move once to `/data/afterparty-sendspin/home` (owned by that user, same identity in Music Assistant) inside
  a directory only root can change (0711; a symlink or anything else there is moved aside). Root never works inside
  a directory that user controls: the control socket lives in a root-owned directory the user may only add to
  (1730, the user's group); a directory that is not exactly as root makes it is moved aside, never reused or
  deleted into, also when switching back to root. The daemon checks the socket before every use (a real socket of
  that user, no symlink) and, since the name could be swapped between that check and the connect, after connecting
  checks who is at the other end (`SO_PEERCRED`) before it sends anything; it reads at most 64 KiB with a deadline, and runs the `sendspin-cli` command client for the
  pairing token as that same user, so root never parses the de-privileged process's output itself. A target
  without its own numbers stays root: a wrong number there must not cost the alarm sound. If the copy cannot be made, that playback runs as root
  and the log says so (an alarm that rings beats one that is safe and silent). No `RLIMIT_AS`: the decode memory
  cap comes with the WAV/decoder fixes. Tests: `TestRunAsArgs`, `TestMediaWithoutRoot`, `TestMediaGstSites`, the
  `SENDSPIN_UID` checks in `tests/sendspin_service_test.sh`, `TestSendspinCtlSockChecked`,
  `TestSendspinCtlReplyBounded`, `TestSendspinCtlDropsRoot`, `TestSendspinCtlPeerChecked` (all failed before).
- **Players without root by default on the Invoke.** `targets/invoke/target.sh` sets one number each for Cast (10954), the
  daemon's media (10951), Sendspin (10952) and UPnP (10953); an empty setting means that number, `"root"` means root
  (`bin/player-user` for the services, `playerUID` in the daemon). sendspin-go and gmediarender now drop root too.
  Sound to a Bluetooth speaker stays root: it goes through the system bus, which admits only root, and opening the bus
  would let a player that was taken over talk to the Bluetooth services. sendspin-cli's one state file (identity,
  pairings) is copied back to `/data/afterparty/sendspin-cli` at every start, read by its own user and never by root
  (`-read-state`: a plain file with nothing but `name = value` lines),
  so a start as root or an older version keeps the same player in Music Assistant; `.synced` is the file as both last had
  it, and if root's differs from it, root played last and its file is taken. The working folders are all in
  `/run/afterparty-players`, which only root can change and the hook makes before any player starts: `/run` itself is
  open to all users. The light ring's sound tap follows no link and maps nothing, since players with and without root
  share its file.
  **Spotify, AirPlay and Snapcast** (10955 to 10957) report to the daemon over its event socket, now open to all users:
  the kernel tells who is at the other end, and a player's user may only report for its own source. They call a readable
  copy of afterpartyd (one for all). librespot works on a copy of the login in `/run`; the lasting one stays root's, and
  the daemon brings a new login back, read as librespot's user (`-read-login`). shairport-sync keeps leave to ask for
  real-time priority (`-run-as-rt`, RLIMIT_RTPRIO), or it stutters when the speaker is busy. Its title pipe belongs to
  its user; the daemon drops lines and values no title has.
  Still root: Tidal Connect, BlueZ.
- **API keys reach less.** A `read` key (Prometheus, scripts) may only read `/metrics`, `/api/status` and
  `/api/settings`; everything else answers 403, so a new route is closed to it by default. Status and settings come
  in a view built from an allow-list (`readview.go`: volume, state, names, times, numbers), so a new field stays
  hidden until it is listed; no addresses, hosts, network names, place or credentials (before, it saw calendar and
  podcast URLs, the TTS address, the Home Assistant URL, station and alarm stream URLs, Wi-Fi network and gateway).
  `TestReadView*` fill every text field of `Settings` and of the status by reflection and fail if one reaches the
  view without being listed, or if a listed one is named like an address or credential. A `full` key still sees
  the settings: it can change them anyway, and the Home Assistant integration uses one. Templates for Home Assistant
  (run with its admin token) and the TTS address (receives every text) change only in a signed-in session; a key,
  including the copy to other speakers, may change the rest of the briefing and gets an error if it tries otherwise
  (copy those by hand). Session only now as well: diagnostics, logs and the syslog target, and every route that
  fetches or renders private sources or searches the network (briefing preview, calendar check, Home Assistant
  options, discovery, Wi-Fi scan, wake word test). A generated web password is no longer logged (logs reach
  diagnostics and syslog): it goes to `initial-password` beside the config (root only) and is deleted when an own
  password is set; while it exists the overview shows the default-password hint, which the daemon never set before.
  Tests: `TestReadKeySettingsRedacted`, `TestReadViewSettingsAllowList`, `TestReadViewStatusAllowList`, the
  read-key column of `TestRoutesTable`, `TestKeyCannotChangeBriefingHA`, `TestDiagAndLogsSessionOnly`,
  `TestGeneratedPasswordNotLogged` (all failed before).
- **First rollout of release 2 rolled back by the watch, as designed.** sendspin-cli as its own user exited at once:
  it reopens its log as `/proc/self/fd/2`, which is alsa-quiet's FIFO, root-owned 0600, so the kernel refused it
  (reproduced on the speaker in `/tmp`: "Permission denied"; with the fix "reopened" as the service user). alsa-quiet now
  makes the FIFO in its own root directory (700), opens it once as fd 3 and removes the path before anything else
  runs; reader and command get their ends from fd 3. With `ALSA_QUIET_UID` (set by sendspin.sh in UID mode) the
  inode changes owner only then, through `/proc/$$/fd/3`, so no path owned by that user ever exists while root opens
  it (review finding on the first version, which chowned the path in /tmp). Verified on the speaker in `/tmp`:
  without the owner change the reopen as the service user is refused; with it, it works, the tokens stay filtered, and
  nothing is left in /tmp. bluez main.conf (device-specific, not in the package manifest) was left uid 1000 by an
  older install; install.sh now writes it 0644 and the transfer is root-owned, so the hook never moves it aside. Second finding of
  that run: the hook's root-owned copies of podium.conf and the CA bundle left their bind mounts on the old inodes
  ("\040(deleted)" in /proc/mounts), and the target tried to mount on top and logged errors. It now detects that,
  unmounts and mounts the new file without restarting podium (same content). Tests: `tests/sendspin_service_test.sh`
  "FIFO von alsa-quiet gehört dem Benutzer", `tests/alsa_quiet_test.sh` (chown only via the descriptor, no path at that time), `tests/first_install_test.sh` "übertragene Dateien", `tests/lockdown_test.sh` "ersetzte Quelle: neu eingehängt" (both failed
  before).
- **Sound files have bounds.** A WAV chunk length near 2^32 became negative in the 32-bit `int` of the speaker and
  looped forever or panicked; lengths are now clamped as unsigned 64-bit values before use, and a test runs the
  parser with `GOARCH=386` in `tests/run.sh`. Nothing longer than 70 s (the 30 s and 60 s limits plus margin) is
  read: a WAV says its length before its samples are allocated (8 bytes each), and GStreamer is stopped as soon as
  its output passes that length, or after 60 s. Before, an ordinary 4-minute song uploaded as an alarm tone needed
  over 300 MB on a speaker with about 400 MB. Read keys no longer reach the sounds list (and its rescan) at all.
  Tests: `TestParseWAVHostileLengths` (on 386), `TestParseWAVTooLong`, `TestDecodeOtherBounded` (all failed before).
- **A new password ends every login, however it is set.** Sessions were stored without any tie to the password, so
  `scripts/set-web-password.sh` (which promised "existing logins end") kept them for up to 30 days, and restoring a
  backup brought its old sessions back. The session file now carries a tag derived from the password hash; on start
  a file with another tag, or in the old format, is discarded (everyone signs in once after this update). Backups
  no longer contain `sessions.json`, and one in an older backup is skipped on restore. Tests:
  `TestSessionsEndOnOutOfBandPasswordReset`, `TestRestoreBringsNoSessions` (both failed before).
- **Installed files belong to root (DEV-3).** `install.sh` packed changed files with the installing machine's uid, and the
  speaker's busybox tar kept it (its tar has no `-o`). The archive now says root. Once per boot the hook walks
  `/data/afterparty` and never adopts what is foreign-owned or writable by others: a file whose content matches the
  package's checksum list (`lib/afterparty-manifest.sha256`: sha256, mode and path of every file, new in every
  package; under `lib/` because older afterpartyd only unpacks known paths) is replaced by a root-owned copy
  (copied, checked, then renamed into place) with the mode from the list, masked to 0755: never setuid, setgid or
  sticky, whatever the foreign file had. The list itself counts only if it and `lib/` are root-owned, not writable by
  others and confirmed via `cd -P`; otherwise everything foreign is quarantined. Anything else is moved aside into
  `.afterparty-refused.*` and logged. Root cause: packages already named root as owner (`make-release.sh`, now
  tested in `tests/release_stale_test.sh`); `install.sh` now does too and extracts with busybox `tar -o` on the
  speaker (`--no-same-owner`; checked on the device: without it busybox keeps uid 1000, with it root). No file is ever changed through its path:
  the hook works only inside directories confirmed by `cd -P` as real and root-owned, repairs a directory's own mode
  only via `.`, and leaves symlinks as they are. A first version chowned and chmodded paths collected by `find`
  (chmod follows symlinks); a review stopped it before release. On an installed speaker the files
  from the installer's uid are package files, so they get root-owned copies; a bind-mounted file (podium.conf, the CA
  bundle) keeps its old, identical copy mounted until the next boot. Tests: `tests/lockdown_test.sh`, seven `$D`
  checks including a swap to a symlink between check and action (four failed before).
- **Leftover copies are reported, not deleted (DEV-6).** The hook logs each `*.bak` in `/data/afterparty` once per boot;
  deciding to delete one stays with a person. Test: "Kopie *.bak" (failed before).
- **Spotify login root-only (DEV-7).** `librespot.sh` runs with umask 077 and sets the cache to 0700 and
  `credentials.json` to 0600. Test: `tests/spotify_cache_test.sh` (two checks failed before).
- **Vendor device key root-only (DEV-8).** The vendor's `startup.sh` sets it to 0644 on every boot. A 0600 copy in the
  root-only run directory is bind-mounted over it; the factory partition is never written, an `umount` undoes it.
  Test: "Geräteschlüssel" (failed before).
- **Files the hook trusts live in the root-only run directory (DEV-10).** The `sshd` stub and the fallback host key moved
  there in round 1. The saved kernel defaults (which the hook writes back as root) and the firewall trial now
  follow; names that would leave `/proc/sys` are skipped. Other flag files in `/run` stay where they are: none of
  them is written back anywhere, and symlinks planted there are already refused (`protected_symlinks` from `boot.sh`).
  After this update the defaults saved before it are not used; a reboot restores them anyway.
  Tests: "untergeschobene Originale", "Pfad aus /proc/sys hinaus" (failed before).
- **Login guesses are counted first (SEC-7).** A try counts as a failure before PBKDF2 runs, so 30 parallel guesses from
  one address get 5 checks, not 30. Locks are per address (IPv6 per /56). There is no lock across all addresses (the
  first version had one; anyone on the network could have locked the owner out); instead all checks share a brake:
  10 at once, then one a second, the rest wait. A full address list (1024) evicts the oldest unlocked entry, never a
  locked one. If all are locked, new addresses share one entry ("overflow"): counted and logged, never locked, braked
  to one check per 10 s with at most 3 queued (30 s ahead); beyond that an immediate 429 with Retry-After, so a
  flood cannot push the queue hours ahead and the owner gets in within seconds once it pauses. This is a deliberate
  trade-off (owner availability over a hard stop; 6 guesses a minute bound brute force). In a usual home
  network (/24) there are fewer addresses than the list holds. The firewall itself limits senders only with `FIREWALL_FROM`.
  The web servers got read and idle timeouts (no write timeout: the event stream stays open). Connections are capped at 8 per
  address and 64 in all; when all are taken, the oldest idle or not-signed-in connection is closed for the new one,
  and connections that never signed in are closed after 10 s idle. Tests: `TestLoginConcurrentGuessesCounted`,
  `TestLoginFailuresBounded` (failed on both earlier versions), `TestLoginOverflowBrakesOnly`, `TestLoginGuessBrake`,
  `TestLoginSaturatedStrictBrake`, `TestWebServerLimits`,
  `TestWebConnLimitsPerIP`.
  Later: the common brake queues at most 20 s ahead (`guessAhead`), beyond that 429 at once. Such an attempt was not
  checked and is taken back (`uncount`), else a flood by others would lock the owner's address. At most 64 sessions.
  Tests: `TestLoginQueueBounded`, `TestLoginUncountLock`, `TestSessionsBounded`.
- **ESPHome port: places for connections without the key** (`src/esphomeapi/limits.go`): 16 in all, 4 per address. When
  all are taken the oldest of them goes, not the new one. A connection leaves this group only with its first
  message encrypted with the device's key (the handshake alone can be replayed), due within 10 s; after that it is
  neither counted nor closed. On a speaker without a key nobody can prove anything, so there the
  limits hold for all. `c.paired` is set before the handshake and says nothing about the client.
- **Two phones on Bluetooth:** BlueALSA lists them in no fixed order, so the current one is kept while it is listed; a
  volume report from another makes that one current (`btagent/volume.go`). That first report is not applied: the
  phone may still hold an old, much louder value. Not yet tried with two real phones.
- **One update at a time, an interrupted one undone (SEC-8, REL-6, REL-7).** `apply-update.sh` takes a lock in `/run`
  (with the holder's pid; a dead holder's lock is taken over). afterpartyd takes the same lock before unpacking (web,
  upload, `-update-file`) and hands it to the script. Upload and rollback refuse while an update runs, and the hook's
  10-minute watch does not roll back during one. Before replacing files the script writes and syncs
  `update-applying`; if a power cut leaves it behind, the hook restores the previous version at the next start.
  Tests: `tests/update_lock_test.sh` (all seven checks failed before), `TestUpdateLockExclusive`,
  `TestUploadRefusedWhileBusy`.
- **castrecv, clients that do not read.** `send()` held the connection's state lock while writing, without a deadline, and
  `admit()` needs that lock for every new connection: one client that never reads its answers stopped Cast for all.
  Writing now has its own lock and a deadline (`writeWait`), then the connection is dropped without the TLS goodbye,
  which would wait again (`stalled_test.go`).
- **castrecv bounds (SEC-9).** Frames above 128 KiB are refused before allocation (senders send at most 64 KiB; the
  existing test uses 70000 bytes), an accept error no longer ends the process, at most 4 connections per address and
  16 in all; when full, the oldest connection without CONNECT gives way, and before CONNECT a sender has 10 s per
  message instead of 30. The info servers have short timeouts. Cast stays off by default. Tests: `TestReadFrameCap`,
  `TestServeSurvivesAndCapsConnections`.
- The Go tests for SEC-7, SEC-8 and SEC-9 named new functions and constants, so before the change they did not build
  rather than fail an assertion.

## Home Assistant review fixes (batch 2)

### Rulings (decision, why, cost if wrong)

- **HA sees `vX.Y.Z.N`, not git describe.** AwesomeVersion reads `v1.0.4-154-ga893433` as a pre-release and orders
  no two test builds, so HA never offered one and `update.install` refused it. The update entity maps
  `vX.Y.Z-N-gHASH` to `vX.Y.Z.N` (tags and anything else unchanged); the full string is in the title (installed)
  and first in the summary (offered; the ESPHome integration shows it as the release notes, so it is only capped at
  48 KiB, below the 64 KiB message limit). The plain form orders right on every HA version, also
  without the ESPHome `_` strip that older HA lacks. The device's own comparison, `VERSION` and package names stay.
  Tests: `TestHAVersion`, `TestFirmwareStateVersions`, `tests/homeassistant/test_version_order.py` (every pair with
  HA's own comparison, both with and without the strip, and the counter-check that the raw strings misorder).
- **One version source.** `tools/version.sh` (`--match 'v[0-9]*'`) for the program, `VERSION` and package names; the
  build scripts had no `--match`, so the device registry showed a work tag. Test: `tests/version_source_test.sh`.
- **Update checks: the schedule, plus HA's connect.** The 30 s state push no longer checks (it went through
  `States()`); only HA's state subscription does, at most every 10 min and never while another check runs. Checks are
  serialised, and only the scheduled one sets the next, so the 24 h plan runs. Status says "up to date (…)" after a
  check without news, but keeps the startup notice (installed, rolled back) until there is news.
- **Wake word reconnects only on a real change.** The device remembers the list it last sent HA; a passed recheck
  after an update leaves it the same, so no reconnect (before: 1–2 per update).
- **Follow-ups repeat the wake phrase**, at least 2.2 s after the run started (HA's duplicate-wake cooldown is 2 s
  per phrase, global). `start_conversation` keeps the empty phrase.
- **Pause/Stop act on every source.** Bluetooth via AVRCP, Cast pauses itself, Spotify/AirPlay/others (no control
  path in this build) are muted until Play or until they start again, as the sleep timer does. A muted source is not
  "playing" for HA.
- **Timers after a reconnect: what HA can tell us.** The ESPHome API reports timers only as changes; HA sends nothing
  for the time the speaker was away and no list on connect. HA does let a device subscribe to entity states, so the
  speaker subscribes to `timer_list.<device>_timers` and reads the first state per connection. That state is only the
  number of running timers (no ids, no time left; the entity has no other attributes). HA keeps the list in memory
  only, so after an HA restart, reload or crash it is empty as well. An empty list therefore cannot tell a cancel from
  a restart, and a shorter one does not say which timer is missing. Ruling: a missed timer is worse than a cancelled
  one that still rings, so after a reconnect no timer is dropped; every decision is logged (`Voice timers after
  reconnect: …`: all still run / n of k, all keep running / none reported, all keep running / n unknown timers set
  while offline cannot ring here). A timer leaves the speaker only on HA's own cancel or finish event while connected.
  HA's `timer_list.get_timers` service would give ids, but a device may call it only with the entry option "allow
  service calls" (off on the test entry; calling it anyway raises a Repairs issue in HA each time), so it is not used.
  Ruling: that option stays off (it lets the device call any HA service, too broad for exact timer matching), and the
  count-based keep-and-log is the final behaviour. Known limit: a timer cancelled or paused in HA while the speaker
  was offline still rings on the speaker (dismiss it there); a timer set in HA while the speaker was offline does
  not ring on it.
  Due timers ring as before (after a restart up to 15 min late). An early "finished" while connected rings at once
  (logged as early only when more than 2 s were left). Tests: `TestESPHomeTimersAfterReconnect`,
  `TestESPHomeTimerFinishedEarly`, `TestESPHomeTimerFinishedOnTime`, `TestESPHomeTimers` (cancel).

- **HA update status with the release check off.** With `UPDATE_CHECK="off"` nothing set the status after a restart
  (the "installed …" notice shows once per version), so HA showed "unknown". The HA sensor now reads
  `release check off (<version>)` then; a start notice or check result still comes first. The web page is unchanged
  (it shows the check-off notice itself). Test: `TestUpdateStatusCheckOff`.

- **No install without a rollback copy.** apply-update.sh saves every replaced file to `.prev` before replacing it;
  the 10-minute watch rolls back from there. Replaced files are hardlinked (free); `podium.conf`, the CA bundle and,
  on a file system without hardlinks, every replaced file are copied. After unpacking, afterpartyd now checks that
  these copies fit with the 8 MB reserve. If not, it refuses before handing over and drops the stage: "not enough
  space on /data for the rollback copy …", shown as the update status in HA. Web, HA button and night install all
  refuse. By hand only: `afterpartyd -update-file <package> -without-rollback` (or `rollout.sh --without-rollback`);
  apply-update.sh then makes no copy, removes an older one and logs it, and the watch cannot roll back.
- **The rollback copy stays after the watch.** The hook used to drop `.prev` after a confirmed update when less than
  60 MB were free, which ended the manual rollback. Now it stays, so a bug found days later is still undone with one
  command (`sh /data/afterparty/apply-update.sh rollback manual`, or Rollback on the web page). The next update
  removes it while unpacking, and only when that is what makes room: only files whose last link is in `.prev` count
  (old versions); hardlinked files still installed free nothing, and then the copy stays and the update is refused.
  The removal happens before the package's checksum is complete (it is read once); a damaged download then costs
  the old copy, never the installed version. The space on the Invoke is the shipped programs (about 57 MB; logs are
  capped at about 2 MB). Tests: `TestUpdateRefusedWithoutRollbackSpace`, `TestUpdateWithoutRollbackOverride`,
  `TestRollbackCopyWithoutHardlinks`, `tests/apply_update_test.sh`, `tests/rollout_test.sh`; for the kept copy
  `TestUpdateMakesRoomFromOldRollbackCopy`, `TestUpdateKeepsRollbackCopyThatFreesNothing`, `tests/hook_test.sh`.
- **HA update status within 255 characters.** HA takes at most 255 characters as a sensor state; a longer status
  (a long error) would not arrive. The HA sensor cuts it at a character boundary; the web page shows it in full.
  Test: `TestUpdateStatusFitsHA`.

- **Leak check before publishing.** `tools/leak-check.sh` (logic in `tools/leak-check.py`, standard library only)
  reports only rule and location, never the value. Rules: private IPv4 outside the example networks, personal home
  paths, MAC addresses (obvious example patterns excepted), email addresses (reserved domains, the allowed identity's
  address and the co-author trailer excepted), SSIDs assigned in text, coordinates, keys and tokens, and private
  patterns from files outside the repository. It scans what git publishes, never the working copy: every blob in
  the index and in what `git add -A` would add (for a symlink that is its target), and a symlink that points out of
  the repository (absolute, or through `..`) is a finding of its own (`link`). `--history <revs>` scans every object in the range: blob contents
  (binary ones too, and blobs that only a merge introduced), file names, commit and tag messages, and author,
  committer and tagger: exactly the identity named in `tools/leak-check.allow`, with zone `+0000`. Exceptions are
  exact lines (path plus a hash of the line's content, `--allow-entry` prints one), with the reason above them;
  there are no whole-file exceptions. Exceptions for the private patterns (`local`) live only in a private file
  next to them (`~/.config/afterparty/leak-allow` or `LEAK_ALLOW_FILE`), read only together with the private
  patterns: in the published file each would show which public line matches a private pattern, so the checker
  ignores them there (with a warning) and `tools/build-publish-branch.sh` refuses to build. Private patterns: `~/.config/afterparty/leak-patterns` and
  `leak-patterns-extra` (or `LEAK_PATTERNS_FILE`); without both (CI) the generic rules apply, and with only one the
  check warns and exits 2. Test: `tests/leak_check_test.sh` (an invented value for every rule and category).

- **No signing in CI.** The fork's key stays offline, so CI never signs: the Sign step, every reference to the
  signing secret and the hand-started beta path are gone from the workflows. A tag builds the packages in a job
  that may only read (no token kept in the checkout) and uploads them as artifacts; a small job that may write
  releases, checks nothing out and runs no repository code creates a draft with `.sha256` files. Signing, the stable
  manifest and the beta channel are done by hand on the offline machine (sign only packages built locally, or whose
  SHA-256 matches a local build). Actions are pinned by commit SHA (release noted beside it); no checkout keeps a
  token (the sendspin update job passes it to the one `git push` that needs it). Go: `toolchain go1.26.12` in every
  `go.mod`, which CI's `setup-go` reads. Test: `tests/workflows_test.sh`.

- **Licences and sources of third-party programs.** `tools/third-party.list` names every program and library of
  another project that a package carries: licence (SPDX), exact source (archive with SHA-256, or Git commit) and the
  package files it ends up in. `tools/third-party.py licenses` fetches those sources, checks them, and writes the
  licence texts to `device/afterparty/licenses/` (plus the Rust crates of librespot from its `Cargo.lock` and the
  Go modules that go into the Go programs, identical texts once) and `THIRD_PARTY.md`. Packages carry them gzipped
  under `lib/licenses/` (a path every daemon version unpacks; about 150 KB instead of 1.3 MB on a small `/data`).
  `make-release.sh` refuses a package with a program that is neither our own nor listed (`check-stage`; a build
  with Tidal is caught there). `tools/third-party.py sources <package>...` builds
  `dist/afterparty-<version>-sources.tar`: this repository at the version's commit (build scripts and patches
  included), every listed source the packages contain, the crates and Go module archives, and `SOURCES.tsv`. ALAC
  follows upstream HEAD, so the invoke package records the built commit (`lib/licenses/alac.commit`) and assembling
  refuses without it. bluez-alsa is built without fdk-aac (`BLUEALSA_AAC=1` for a build of one's own). Tests:
  `tests/third_party_test.sh`, `tests/bluez_build_aac_test.sh`.

- **Published history.** The published `main` is the original project's history up to `v1.0.4` (here 5cd3dc0), without the flashing tools,
  followed by Afterparty's changes as a series of readable commits, one topic each, that end in exactly the tree of
  the working branch. The series was rebuilt from content, not copied: each commit takes the final form of the lines
  of its topic (assigned by `git blame` of the working history), so no intermediate text of the working history is
  published; only the end of the series is built and tested as a whole. Author and committer are the identity in
  `tools/leak-check.allow`, times are `+0000`, every message ends with the `Co-Authored-By` line, and `tools/leak-check.sh
  --history 5cd3dc0..main` finds nothing with and without the private patterns. The README's "Where this comes from"
  shows how to verify the base and read every change. From here the history only grows: new work is plain commits
  on top (RELEASE.md, "Publishing to the repository"). The earlier squash onto `v1.0.4` is gone;
  `tools/build-publish-branch.sh --onto <published commit> --from <branch> --branch <name> --message <text>` remains
  for putting the tree of a private branch on top as one checked commit. Test: `tests/publish_branch_test.sh`.

- **Project page without third parties.** `docs/index.html` no longer loads upstream's style kit, script or web
  fonts: its own `docs/site.css` (system fonts, the web interface's colours, light and dark) and `docs/site.js`
  (language switch, copy button) sit next to it, and a Content-Security-Policy meta allows only those
  (`default-src 'none'`, scripts, styles and images from `self`). The one inline style moved into the CSS. Checked
  in Chromium at 1280, 390 and 320 px: no request to another server, no CSP error, no horizontal scrolling. Test:
  `tests/fork_identity_test.sh`.

## Renamed to Afterparty (December 2026)

The fork is called Afterparty (identifier `afterparty`, daemon `afterpartyd`, data under `/data/afterparty`). It
started from Leuchtfeuer by shrippen; the README says where it came from. `LICENSE`, the upstream entries of
`CHANGELOG.md` and the release history on the project page keep their original text.

- **Stays the same on an installed speaker:** Cast and UPnP UUIDs (from the MAC), the Sendspin client id (its key
  moves with `/data/afterparty-sendspin`), the AirPlay, Spotify, Bluetooth and UPnP names (from `DEVICE_NAME`), API
  keys, sessions (see the salt below), the update key and signature format, and Home Assistant's
  entity ids. Changed: the ESPHome node name becomes `afterparty-<last six MAC digits>` on every speaker. Home
  Assistant 2026.12 accepts that without a repair: it connects by address, the MAC still matches, and it stores the
  new name. The update entity's title reads "Afterparty …"; peer discovery uses `_afterparty._tcp`; MQTT ids, the
  default device name (empty `DEVICE_NAME`) and the integration's domain are `afterparty`.
- **Session salt, in two steps.** `sessions.json` is bound to the password hash by a tag built with a salt; up to
  release 5 the salt carried the former name. Release 6 accepts a file tagged with either salt and saves it with the
  new one (`afterparty-sessions`) right away, so nobody is signed out. From release 7 on only the new salt counts: a
  file still tagged with the old one (only possible when 6 was skipped, which the signature header prevents) ends
  its sessions once.
- **Kept on purpose:** MQTT: the retained discovery entries and the availability topic under
  the former name are emptied on every connect, as they are for `invoke`, so Home Assistant removes those entities
  instead of keeping them as orphans. Backups with `leuchtfeuerd.json` stay readable like those with `invoked.json`.
- **Signature header, in two steps.** The first line of a package signature and of a channel signature is part of
  the signed bytes, and installed speakers check exactly that line. Up to release 6 it carried the former name.
  Release 6 (`v1.0.4-223-ge86b7cd` and its follow-up `v1.0.4-224-gf675ef4`) is the bridge: its verifier accepts the
  old and the new line (`afterparty-release-v2`, `afterparty-channel-v1`), and it signed with the old one, so
  release 5 installed it. From release 7 on, packages and channels are signed with the new line only. Release 5
  refuses them, so a speaker cannot skip release 6: `tools/make-channel.sh` puts a package with the new line only
  into a channel whose published manifest (`--after`) is at release 6 or later, or into a channel that was never
  published (`--new-channel`; `tools/publish-beta.sh` uses that only when the beta release does not exist, not
  when its manifest fails to download), and a speaker that is still on 5 needs release 6 installed by hand first
  (`scripts/rollout.sh` or the web interface). Later, a separate decision: drop the old line from the verifier once
  every known speaker runs release 7 or later. Key and checks are unchanged throughout. Tests:
  `src/relsign/release/compat_test.go`, `tests/make_channel_test.sh`, `tests/publish_beta_test.sh`; each release package is also checked against
  the verifier of the release before it and of release 5.
- **The move on the speaker** (`device/afterparty/migrate.sh`) moves `/data/leuchtfeuer`, `-dns` and `-sendspin` to
  their new names, with a launcher in `dnsmasq.conf` that finishes the move after a power cut at any step, and
  renames the settings, logs, `/run` and the firewall chain; it takes over the running watchdog feeder. Release 5 did
  this on an installed speaker. It stays: it is also how a speaker with upstream Leuchtfeuer switches to Afterparty
  (`install.sh` runs it, and the settings file, the old program names in `.remove` and the old firewall chain are
  handled for that). Why the launcher: an interrupted move must never leave a speaker without its only autostart.
- **From release 6 on**, only what served our own way back is gone: `migrate.sh` has no reverse path any more
  (rollback to release 4 or older after the move is not possible; `dnsmasq.conf.orig` stays in the launcher
  directory as a manual aid until the next update), and an update over the network no longer moves: on a speaker
  that still has `/data/leuchtfeuer` as a directory, `apply-update.sh` stops before changing anything and points to
  `install.sh`, which still moves (`scripts/rollout.sh` checks the same). The first update after the move removes the
  launcher directory `/data/.afterparty-migrate`. Also removed: the update lock and `LEUCHTFEUER_NO_PREV` handed
  over by the old daemon, stopping processes by their old pid files, and browsing `_leuchtfeuer._tcp`.
- **Still there for a while:** the links `/data/leuchtfeuer`, `-dns` and `-sendspin` (root, relative): the running
  dnsmasq reads the old name-server paths until it restarts. `migrate.sh dnsmasq-start` (dnsmasq itself starting
  `boot.sh`) removes them one dnsmasq start later than needed: the state at that moment does not say what this
  dnsmasq read (it may have read the old `dnsmasq.conf` just before a concurrent install or update finished the
  move, and would keep using the old paths, which someone could then take over). So the first start after the move,
  with no old path left in `dnsmasq.conf`, only leaves a marker (`/data/afterparty/.links-drop-next`); the next start
  of dnsmasq necessarily began after it and read the new paths, and removes the links: only links of ours that point
  at the matching new directory. In `/run`, the old heartbeat names stay links for the watchdog feeder that
  runs since boot; `/run` is empty after a restart. The `leuchtfeuer_session` cookie is accepted until the last
  session from before the rename has expired (30 days after 22 December 2026); it goes in the first release after
  that.
- **Linux computers (generic package):** the move covered the Invoke only. On a Linux install from before the
  rename, the web interface refuses the new package as a whole (it contains the new service file, which the old
  version does not accept), so nothing is half installed. To change over: stop and disable the old service, install
  the new package with `setup.sh`, and copy the settings file and `config` across. (The generic package was removed
  later; see *Invoke only*.)
- **Leak check:** a new rule `name` reports the former name (any case) in any line or file name without an exception.
  The exceptions cover the thanks, upstream links, upstream history and the transition code above. The private
  pattern and exception files moved to `~/.config/afterparty/`.
- Tests: `tests/rename_migrate_test.sh` (the move with a power cut after every step, `/run` and the watchdog feeder,
  links removed only at the second dnsmasq start after the move and only ours, the race with a concurrent move), `tests/rename_update_test.sh` (update refused on the old
  layout without a change, launcher removed, pid files read without a helper program, watchdog kept informed),
  `src/afterpartyd/sessions_bind_test.go` (sessions with the old salt carried over), `src/relsign/release/compat_test.go` (exact signed bytes for both header
  lines, what release 5 accepts and refuses), plus cases in `rollout_test.sh`, `lockdown_test.sh`, `hook_test.sh`,
  `leak_check_test.sh`, `fork_identity_test.sh` and the Go tests (session cookie, peer services, node name, MQTT
  topics, backups).

## Update and hook: no hung helper, watchdog kept informed (release 6)

- **What happened:** during the update to release 5 the update script hung for about three minutes in
  `p=$(cat …sendspin.pid)`. The `cat` process never opened its file (only descriptors 0 to 2), ran at full CPU almost
  all in the kernel, and made no system call under strace. The page-fault counter rose by about 470 million in those
  minutes (normal is a few hundred per second): a minor-fault loop in the kernel while starting the program, not
  the file. The same night the watchdog feeder logged "no sign of life" three times (once for 60 s, nearly a
  restart), and the hook logged steps of 5 to 17 s. The kernel log no longer reached back that far.
- **Fix:** small files (pid, state, kernel values, `/proc/uptime`) are read with the shell's own `read`, without
  starting a program: `rdv` in `hook.sh` and `targets/invoke/target.sh`, the same in `boot.sh`, `apply-update.sh` and
  `migrate.sh`. Multi-line files and comparisons of whole files still use `cat`.
- **Watchdog during an update:** while hook and services are stopped, `apply-update.sh` writes `<uptime> update`
  to `afterparty-busy` every 5 s, so the feeder keeps feeding as it does for a ringing alarm (at most 10 minutes,
  `wdMaxDefer`), instead of restarting the speaker in the middle of an update. It stops once the new hook writes a
  fresh heartbeat, and after 300 s at the latest.
- Tests: `tests/hook_test.sh` ("ohne cat gelesen": a `cat` that hangs on pid and state files), and
  `tests/rename_update_test.sh` (busy note while the services restart; it ends once the new hook lives).

## Log to Home Assistant, watchdog renewed after an update

- **Log:** `SubscribeLogsRequest` was accepted and ignored. Now the lines of all services (`logs.go`, the same reader as
  the web page and syslog) go to connections that asked, cleaned with the rules of the diagnostics package
  (`esphome_logs.go`). Only encrypted connections with the key get here. Our lines carry no level, so it is guessed from
  the words; Home Assistant asks for "warning" unless its own log level for the integration is lower. At most 120 lines
  a minute, since each one lands in someone else's log.
- **Watchdog:** the feeder survives an update on purpose (it guards the update), and then kept the old program until the
  next restart. After "Update confirmed" the hook closes it properly and starts the new one a second or two later. With
  three short starts counted it waits, since the new one would not be started.

## Music Assistant not found after a restart

- Without `SENDSPIN_SERVER` the player searches by mDNS (hashicorp/mdns 1.0.6; 1.0.7 is the same here). The server's
  answer can list the A record before the SRV record. The library then filed the address under a host name it could not
  place yet and lost it; only a second copy of the answer within the same 3 s search completed the entry.
- With our firewall on (the default) only one copy arrives: the server answers once directly to the query's own port and
  once by multicast, and the direct one matches no known connection (the query went to 224.0.0.251), so it is dropped.
  Opening source port 5353 is no way out: anyone could then reach every UDP port by using it as source.
- The order in the server's answer is fixed until the server restarts and random after that (python-zeroconf keeps the
  records in a set). So it can work for weeks and then fail at every search, until another device's query brings a
  second multicast answer in time. One speaker searched for 15 minutes after an update.
- Shown in network namespaces with these firewall rules, a real python-zeroconf and the real library: address first
  0 of 3 searches, with the patch 3 of 3; without the firewall all found.
- Replaying a real answer: one copy "not found", two copies "found"; with
  `tools/patches/sendspin-mdns-record-order.patch` one is enough. The patch's test runs in `tools/build-sendspin.sh`.
  Not reported upstream yet.

## Sounds: one list of what is played

- The page listed every WAV file of the stock system by file name. Its programs name only three that sound in use
  (`S_311` start-up, `S_307` and `S_308` Bluetooth; `S_309` for the reset button is silenced), and btagent's "cancelled"
  uses `S_304`. No other program or script on the speaker names another one, apart from the vendor's bug-report tools.
  So the list shows these four and Afterparty's six tones under real names (`role` in `/api/sounds`, from `hw.Cues` and
  `hw.StartSound`); the rest is folded away, still replaceable.
- **Tone after the wake word:** `tone-wake.wav`, at most 2 s, because the speaker listens while it plays. Off:
  `Settings.Voice.WakeSilent`, switch "Wake sound" in Home Assistant.
- **Found on the way:** at 8 connections per address a new one was refused even if the others were resting. One browser
  window holds up to 6, so a second one stayed empty. Now the longest resting one of the same address makes room.

## Update: a step that hangs is stopped, watchdog on by default

- **What happened:** an update stopped right after "applied", with hook and services already ended. The speaker stayed
  silent until the hardware watchdog restarted it about 8 minutes later; the update then finished. Which step hung is
  not known, the log had nothing. An earlier update hung on one `cat` (section above); reading small files in the shell
  removed that one step, not the cause. The cause is still open. The fault counter did not show that the short stalls
  of the hook (5 to 40 s) come from the same page-fault loop.
- **Fewer process starts in the hook:** the stalls happen when processes start, and the hook started most of them, about
  580 per pass. Header lines, ports and the firewall list are now read by the shell itself. Measured off the speaker:
  folder, firewall and service checks 92 processes instead of 762, same resulting rules. Whether the stalls get rarer is
  still to be seen. Keep new per-pass code free of `$(...)`, pipes and small tools where the shell can do it.
- **Guard:** `apply-update.sh` starts `afterpartyd -update-guard <pid>` before it stops anything. It kills a process
  below the script that has had no child for 60 s without a break, and names it in `hook.log`; the script carries on.
  A separate program, because every pause in a shell loop starts a program that could hang too. The hook and the services
  are not below the script. It covers the restart only: replacing the files runs before it, with everything still up.
- **Hook that hangs while starting:** `boot.sh` has ended by then, so the guard does not see it. After an update the script
  goes back to the previous version, as before. After that, after any rollback, and after an update without a rollback
  copy, it waits for a sign of life too and starts everything once more (`confirm_back`).
- **Watchdog for everyone:** the heartbeat may be 300 s old (was 150): one speaker had stalls just past 150 s that
  ended by themselves, and a restart would have cut off the music. The brake after 3 short starts no longer stays for
  good: after 30 minutes of running the watchdog is armed again, since three short starts can also be someone unplugging it.
- **Left as it is:** if another program holds `/dev/watchdog`, the hook tries again on every pass and logs it (never
  seen). A power cut in the second between replacing the files and the switch leaves the watchdog off.
- **Watchdog default:** `WATCHDOG="on"` in the template. Settings files written before carry the old default `"off"`,
  so the first update from a version without `watchdog_default_on` switches it on once; a later `"off"` stays.
- Tests: `src/afterpartyd/update_guard_test.go`, `tests/update_guard_test.sh`.

## Update whose hook never starts

- **Gap (B6):** only the hook's loop watched an update. A new version whose hook hangs or dies before its first pass
  was never rolled back: no services, no web interface, no way back without SSH.
- **In the same start:** `apply-update.sh` keeps running after the restart, with its functions in memory and the update
  lock held, so nothing in the new package can break it. It waits for a heartbeat (`afterparty-hook.alive`) newer
  than the restart and a running afterpartyd, 120 tries of 2 s. Why so long: a pass with a slow firewall step has taken
  over 30 s on a speaker. Without them it rolls back with the reason "hook did not start". The update counts as busy
  for those seconds, so a second update or an erase waits.
- **Across restarts** (watchdog, power): `boot.sh` counts starts by dnsmasq with `update-pending` or `update-applying`
  present in `update-starts`; the hook's first complete pass deletes it. The third such start rolls back instead of
  starting the hook. Not counted: calls by the installer or the update itself, and restarts of Erase all settings, which
  restarts before the loop on purpose. Cost if wrong: someone who cuts the power three times within the first
  half minute after an update gets the previous version back.
- **Not covered:** a new `boot.sh` that is itself broken, and an update installed without a rollback copy.
- Test: `tests/update_start_test.sh`. Not yet run on a speaker.

## Playback and a hung daemon (release 7)

- **Playback outlives no restart of afterpartyd** (C7). Before, `gst-launch` and `aplay` ran in their own process
  group only: an update, Home Assistant's restart button or a crash while the radio played left a player that
  neither the speaker nor Home Assistant could stop. Now every player child gets SIGTERM when afterpartyd ends
  (`Pdeathsig`, also on a crash), and each running player is listed as "pid start-time" in
  `/run/afterparty/players`; at its start afterpartyd ends what is still listed there and is still the same process
  (start time from `/proc`), so a reused pid is left alone. Tests: `player_orphans_test.go` (a parent that exits
  takes its player with it; the start sweep ends the previous run's player and spares a foreign process).
- **A hung afterpartyd is restarted** (C8). The scheduler writes its tick to `/run/afterparty/alarm.tick` every
  5 s. The hook remembers the tick's content and the uptime (`/proc/uptime`, not the clock, which can jump at boot)
  when it last changed; unchanged for more than 60 s while afterpartyd runs means hung. The hook logs it, stops
  afterpartyd (SIGTERM, SIGKILL after 5 s if needed) and counts it as a failure even after a long run, so repeated
  hangs back off like crashes and three of them right after an update roll it back. Missed alarms within 10 minutes
  are made up after the restart (REL-2). Tests: `tests/hook_test.sh` (40 s old: runs on; a new tick restarts the
  measurement; a clock set back is a change, not a hang; 65 s: stopped, logged, counted, started again).

## Project address

The fork's address is `https://github.com/framefilter/afterparty`. Clone commands, issue
links, the project page, the HACS address, the integration manifest, `install.sh --prebuilt` and the release check
point there. The thanks in both READMEs, the original's history (`CHANGELOG.md`, the changes on the project page) and
the note on its project page keep pointing at the original; `tests/fork_identity_test.sh` fails on any other link to
it. CI lost the original's status reports to its own Gitea. The README's install section walks a factory-fresh
Invoke to Home Assistant over ESPHome, switching from Leuchtfeuer and updating; the same test checks that every file
and option it names exists, and that it says the first install on a factory-fresh Invoke has not been run yet (B14).
The flashing tools have since moved to the install tool, a project of its own.

## Docs that described the original's process (release 8)

- `RELEASE.md` is now this fork's procedure: build and sign offline, verify also with the verifier the speakers run,
  install with `scripts/rollout.sh`, channel manifests by hand across the bridge; CI only builds a draft. Before, the
  rename had turned the original's steps into claims that the original project publishes Afterparty and signs in
  CI. `ROADMAP.md` (the original's plan, rewritten by the rename) is gone.
- `docs/INVOKE.md` (EN and DE) no longer tells maintainers to store the signing key as a CI secret;
  `tests/fork_identity_test.sh` fails if any doc names that secret again (the original's history in `CHANGELOG.md` aside).
- `src/wakeword/NOTICE`: `hey_jarvis.tflite` is the model file shipped with pymicro-wakeword (commit 84d4747, the
  same bytes), not a copy from the model collection; `speech.wav` comes from rhasspy/pymicro-features (commit
  96bd69c), whose address resolves.

## Sweep before publishing

Before the repository goes public every tracked file was checked and kept, fixed or removed:

- **Removed:** the original's instructions for its AI agents and its own process: `CLAUDE.md`, `RULES.md` (rules for
  all of the original author's repositories: their Gitea, PR reviews, the Kante design kit), `REVIEW.md` (the guide for
  its automated PR reviewer), `AUDIT.md` (its code audit) and `.gitattributes`, which only kept those files out of
  source archives. `.gitea/` had already gone with CI. `demo/shots.json` (configuration of a screenshot tool that is
  not part of this repository).
- **Trimmed:** `demo/world.json` was the demo world shared by all of the original author's projects; the speaker demo
  reads only its speaker part, which stays.
- **Fixed:** documentation that no longer matched the code, references to the removed files, headers that told the
  reader to sync a file from the original's rules repository or design kit, notes about particular speakers and
  working sessions, and references to commits of the unpublished working history. Two rename tests that passed but
  never ran are now part of `tests/run.sh`; `.gitignore` lost its duplicates.
- **Kept on purpose:** `structure.baseline` and `tools/structure-check.py` (`tests/run.sh` runs the check),
  `docs/RESEARCH-NOTES.md` (the original author's research on the Invoke, with paths adapted), the original's release
  history in `CHANGELOG.md` and on the project page, and German texts from the original that are still correct. The
  former name stays where old installs are moved or recognised (migration, MQTT clean-up, the old signature header).
  The web interface keeps its stored language key `shrippen-lang`, from the original's design kit: renaming it would
  reset everyone's saved language once, for no gain.

## Invoke only

The project supports the Harman Kardon Invoke only; the generic Linux target (`targets/generic/`, `setup.sh`, the
`generic-<arch>` packages) is gone.

### Rulings (decision, why, cost if wrong)

- **The target abstraction stays.** `registerTarget`, the capabilities and `targets/<id>/` still describe the Invoke;
  `docs/TARGETS.md` now explains how. Why: removing it would be a large rewrite for no gain, and the extension checks
  keep Invoke-specific code in one place. Cost if wrong: a little indirection.
- **Generic-only features in shared code went with it:** afterpartyd's own volume (`softVolume`, the mixer's master
  value), the hook's ALSA base configuration, `ALSA_OUTPUT`/`ALSA_CARD` for the services, the rewrite of the
  installation path in `asound-music.conf`, the systemd restart in `apply-update.sh`, `--arch` in the package scripts,
  the Tidal module and the generic Tidal bundle. The update allowlist no longer accepts the generic package's own files
  (`setup.sh`, `afterparty.service`, `config.example`, `ARCH`). Why: nothing on the Invoke uses them. Cost if wrong:
  bringing one back from history.
- **Nothing changes for installed speakers:** the package is still `invoke`, signatures, channels and the rename
  migration are untouched. A config with `TARGET="generic"` falls back to the Invoke; without a `target.sh` the hook
  no longer reports a target name and afterpartyd takes `TARGET` from the config.
- **Tests keep their checks** with the Invoke or a target defined inside the test (`target_test.go`, `hook_test.sh`,
  and a test-only package name in the signature and channel tests). Tests that only covered generic behaviour
  (`generic_e2e.sh`, `module_test.sh`, the soft volume) were removed.
- **History stays as published:** the original's release notes in `CHANGELOG.md` and on the project page still list
  the generic packages of 1.0.2.

## Regional cleanup and ESPHome only

The rule: keep what makes the Invoke a good speaker on its own, for anyone, anywhere, with or without Home Assistant
(radio, receivers, alarms, timers, the web interface; translations and the original's German texts stay). Remove
data sources, rules, presets and defaults that only fit one region, and code for other platforms. Where a feature
mixes both, keep the feature and drop or replace the regional part. Home Assistant connects one way: ESPHome.

Removed: the German public holiday engine (and the per-alarm switch), the briefing items severe weather warnings and
pollen (German weather service), the German and US national news presets, the regional station and country presets,
the Germany-first defaults (time zone, briefing language, stations, the waste collection slot), MQTT, Afterparty's own
Home Assistant integration (`custom_components/afterparty`, `hacs.json`) and the Wyoming voice satellite. Replaced or
added: the full CLDR Windows time zone table, °C/°F and 12/24-hour briefing settings, and on the ESPHome device what
only MQTT offered (now playing, timer number and count, alarm state, Wi-Fi loss, last boot, door bell and beep, the
device buttons as event entities).

### Migrations (on load; tested)

- Briefing items of the removed types (`warnings`, `pollen`) and their `region` field drop out of saved settings, and
  out of a briefing saved by an older speaker, a backup or the API (`dropRemovedBriefItems`; `TestSettingsFrom104Cleaned`
  with `testdata/settings-1.0.4.json`, shaped like a speaker's file).
- `holidays` and per-alarm `skipHolidays` are ignored and vanish at the next save. A saved `mqtt` section, password
  included, too.
- Settings schema 2: any saved `homeAssistant.link` becomes `esphome`; voice mode `wake` (wake word in Home Assistant,
  Wyoming only) becomes `local`; the Wyoming `port` is dropped (`TestSettingsFrom104Cleaned`, `settings_check_test.go`).
- API keys: they were refused while Home Assistant used ESPHome and now work in every mode. On a speaker that was in
  ESPHome mode, all keys are removed once (which key was made for what is not stored, and none worked there), so
  forgotten keys do not come back to life. A marker in the settings (`apiKeysPurge`) stays until the emptied key file
  is saved; until then no key is accepted and none can be created, and the next start retries
  (`TestMigrateAPIKeys`, `TestMigrateAPIKeysSaveFails`). Speakers on the integration keep their keys.
- The ESPHome API opens whenever a Home Assistant address is allowed (`voice.allow` or an IP in the Home Assistant
  URL), whatever the old link; with none it stays closed without an error (`TestESPHomeIsTheConnection`).

### To remove in the next release

In [TODO.md](TODO.md), X1 to X3.

### Data that needs regenerating

- `tools/gen-windows-zones.py` builds the Windows time zone table from the CLDR archive pinned in
  `tools/third-party.list`; the weekly pin check reports a new CLDR release. Regenerate, review the diff, update the
  pin and the licence files (`tools/third-party.py licenses`).

### Merging from upstream

Upstream still has the holiday engine, the German presets, MQTT, the integration and Wyoming. When merging, drop
changes to those files and settings instead of reviving them; port a fix only if it touches shared code (the voice
core in `voice.go`, the alarm scheduler, the briefing). Watch new regional defaults (time zone, language, stations,
feeds) and anything that reads `homeAssistant.link` or adds an MQTT topic: map it to an ESPHome entity instead.

## Erase all settings

An owner can start over without a PC: hold the reset button through a short countdown, or use System > Backup & update in the
web interface (current password required). Everything the owner set is erased and the speaker restarts unconfigured, in
setup mode; the installed Afterparty and its rollback copy stay. The user-facing name is "Erase all settings" /
"Alle Einstellungen löschen", kept once per language: `eraseLabelEn`/`eraseLabelDe` (`erase_plan.go`, log lines and
errors) and `ERASE_TEXT` (`web/pages/settings.js`, label and warning). Internal names say `erase`. It is not called a
factory reset: the speaker stays on Afterparty.

### What the stock software does (read from its programs, nothing run)

- **Wi-Fi.** The credentials live in the Libre settings in NAND (`ssid`, `security`, `passphrase` and the
  `HN_SSID_*`/`HN_PASSPHRASE_*` lists), written by the setup page of the access point (`HandleSACConfiguration` in
  `libreconnect.so`) and kept by the `LibreEnv` service. `/data/wifi/wpa_supplicant.conf` is rebuilt from
  `/system/etc/wpa_supplicant.conf.in` at every start, so it is not where they are kept. With empty Libre settings the
  speaker opens the setup access point `HK Invoke_XXXXXX` (192.168.43.1).
- **Harman's reset** is `/usr/sbin/factory-reset`: LED feedback, `stop podium`, `rm -rf /data/*`, then
  `SetFacDefault`, which erases the Libre settings in NAND and restarts (it restarts even if the erase fails). The
  factory data (`/factory_setting`, `/caldata` with the Libre defaults) is not touched.
- **The reset button.** The MCU decides short versus long; `mcu-interface` gets a code, never a press or a release.
  A short press of the reset button plays `S_309_d_pinreset.wav` and runs `factory-reset` directly (it is never
  published); the long press is published as `com.harman.test.inputEvent ["reset-long", "0"]`, and no stock program
  reacts to it. **So on an Afterparty speaker a poke of the reset pinhole deleted all of `/data`, Afterparty and its
  autostart included, and left plain StockRoot with its open adb root shell.**

### Rulings (decision, why, cost if wrong)

- **Wi-Fi goes the vendor's way:** the last step is `SetFacDefault`, the same program Harman's reset ends with. Why:
  it is the path that is known to bring the setup access point back; writing the Libre settings ourselves is not.
  Cost if wrong: a speaker that keeps its Wi-Fi (everything else is erased), not one without any network.
  `SetFacDefault` and `getenv` hang without Android's properties: `ANDROID_PROPERTY_WORKSPACE` and the open file it names
  (descriptor 9), which init hands to boot script, hook, afterpartyd and the erase. An SSH session has neither, so do not
  try them there. A restart by `SetFacDefault` took up to 25 s on a speaker; it may run for 3 minutes.
- **Vendor data in `/data` is emptied like Harman's reset, except Afterparty and its autostart** (`dnsmasq.conf`,
  `afterparty-dns`, the rename links and `.afterparty-migrate`): the vendor recreates its own folders at boot, and a
  missing `dnsmasq.conf` would be recreated without the autostart line.
- **Inside `/data/afterparty`, the package list decides.** Every file named in `lib/afterparty-manifest.sha256` stays,
  and so do the rollback copy and update state, the SSH host keys of this install, `disable-adb`, `disable-hook` and
  the vendor's original autostart file. `config` goes back to the template's defaults (`device/afterparty/config.example`,
  checked by a test) and keeps only `UPDATE_PUBKEY`; `authorized_keys` is emptied; the Bluetooth name in `main.conf`
  goes back to "HK Invoke". Everything else is erased, unknown files included. Without the package list nothing is
  erased. Cost if wrong: a program installed outside the package would be erased (the dry run below found none).
- **Crash-safe by a marker written first** (`erase-pending`: `files N`, then `wifi N` before each try of the vendor
  program, `wifi-failed N` when it returned, did not restart within a minute, or left the Wi-Fi in place). The
  trigger writes it and starts `afterpartyd -erase-now` detached; that closes the watchdog cleanly (no restart
  mid-way), stops the hook and the services and waits for them (afterpartyd saves on exit). After a power cut the
  hook runs `afterpartyd -erase-resume` at start, before any service, and it carries on. The update lock is held
  throughout and an erase is refused while an update or rollback runs; the restart is not counted as a failed update
  (service state lives in `/run`).
- **Never "done" when something stayed.** Deletions run before the resets (space first); a delete that fails or a
  folder that cannot be read counts. Then the marker stays at `files N`, the speaker restarts and the next start tries
  again; after three tries the result is "incomplete", the Wi-Fi is left alone (the speaker stays reachable and can
  say so) and it restarts normally. The result (`erase-result`: done, wifi-kept or incomplete, with the reason) stays
  until the next erase or until the owner notes it in the web interface, which shows it after sign-in; `hook.log`
  says it in plain words.
- **The Wi-Fi is checked, not assumed, setting by setting.** After the vendor program's restart, afterpartyd reads
  the same Libre settings it erased (`getenv ssid`, `passphrase`, `HN_SSID_0..7`) and compares each with a salted
  SHA-256 of its value from before the first try (kept only until the end). Empty: erased. Same fingerprint: still
  the old value. Different: the owner already set up a Wi-Fi again (the hook only runs once the speaker is online).
  Done only when nothing old is left. Old values and nothing new: another try, at most three, then "wifi-kept" with
  the names. Old and new mixed (say a new network but an old entry in the list): "wifi-kept" with the names and no
  further try, because a try would erase the new network too. Unreadable: "wifi-kept, could not confirm".
- **Physical-presence checks were out of scope: network attacks come first, taking over a
  speaker in hand does not.** So there is no confirming press for the erase and no proof that a press came from the speaker.
  Changed later: the first password now needs a press ("Safe for the owner, and still recoverable"). Known and accepted: button events arrive over Harman's WAMP router
  (bonefish on 9998/9999, bound to all addresses), which the firewall drops from the network, but on the speaker any
  program can publish there, also one without root rights (the Invoke's 3.8.13 kernel has no iptables owner match and
  no input devices), so a program on the speaker could fake `reset-long` and erase the settings.
- **After the erase there is no web password; the sign-in page asks for one, as after a new install.** The marker
  `password-open` makes afterpartyd skip the generated password; the sign-in page sets the new one once, only under
  an IP address or one of the speaker's own names (the `Host` header: against DNS rebinding), not when the
  connection's local or remote address is in the setup access point's network (unreadable addresses count as that),
  and never with an API key. Then the setup card runs. Login and the other routes keep accepting any name: a
  rebinding page gets no session cookie, and owners who reach the speaker under a name of their own router would be
  locked out.
- **Nothing of the web interface over the setup access point.** The firewall drops the web port, and the HTTPS port
  when `WEB_TLS` is on or acme, on `p2p0`, except the ports Harman's own setup needs there (443, 12345, 53). For those,
  afterpartyd refuses every request whose local or remote address is in the setup network (`setupNetGuard`); the
  Wi-Fi setup (`scripts/wifi-setup.sh`) talks to Harman's page, not to afterpartyd.
- **Button: hold and count down.** The stock reset is replaced while Afterparty runs: `vendor_reset_off` in
  `targets/invoke/target.sh` mounts a stub over `/usr/sbin/factory-reset` (it passes on a short press as the button
  `reset`, short; the init service `factory_reset` gets nothing) and a short silence over the reset sound; the stub
  is rewritten and mounted again when it differs (an update without a restart). `reset-long` starts a 5 s countdown
  on the ring (red, pulsing, emptying; it comes before the vendor's own ring displays), and at its end the erase
  starts. Any button during the countdown cancels, so letting go early is harmless. Against a stuck or noisy button: a
  repeated long press neither restarts nor shortens the countdown, short presses alone never erase, and a long press
  in the first 2 minutes after start marks the button as stuck until it is pressed briefly.
- **Not from Home Assistant:** there is no action for it in `app.Do`, so neither ESPHome nor the API can start it;
  `/api/system/erase` takes a browser session and the current password (rate-limited like the sign-in).

### Checked on the speaker (dry run only)

`afterpartyd -erase-dry-run` lists what would be erased, reset and kept and changes nothing. Run on one speaker from a
copy in `/tmp` (the installed program untouched): 90 package files kept; rollback copy (13 files), update state, host
keys, `disable-adb` and `dnsmasq.conf.orig` kept; `config`, `authorized_keys` and `bluez/etc/bluetooth/main.conf`
reset; settings, sessions, API keys, ESPHome key, own certificate, sounds, wake words, Spotify cache, Sendspin
identity, Bluetooth pairings, logs and alarm state erased. In `/data`: Afterparty, `afterparty-dns`, `dnsmasq.conf` and
the rename links kept; `wifi`, `bluetooth`, `misc`, `property`, `crash`, `data`, `upgrade`, `audio-ui`, the DNS and
DHCP files and the Sendspin identity (recreated by the service) erased. `/factory_setting`, `/caldata` and `/config` are present and never
touched; `SetFacDefault` is found. The dry run first showed the host keys' `.pub` files and the rename links as
erased; they are kept now.

### Tests

`erase_test.go` (kept versus erased on a speaker-shaped tree, dry run changes nothing, no package list means no
erase, resume after a power cut in each step, three Wi-Fi tries, defaults equal the template, services stopped
first), `erase_hold_test.go` (fires at the threshold and once, cancels on any button, repeated long presses and
bouncing never fire, stuck button after start, no button action from the countdown, the erase started once at the
end of the countdown and not after a cancel), `erase_retry_test.go` (retries and then "incomplete" when something
stays, deletions before the config reset, an unreadable folder counts, the Wi-Fi check per setting: empty,
unchanged, only the list unchanged, set up again, new with an old list entry, same network with a new password,
unreadable), `erase_web_test.go` (session and password required, API key refused, cross-origin refused, rate limit,
refused during an update, first password once, only under the speaker's own names, not from the setup network by
either address, the whole web interface refused from the setup network, the result shown until noted),
`events_button_test.go` (the forwarded short press), `hook_test.sh` (resume before the services) and `lockdown_test.sh` (stub mounted, an old stub replaced and mounted again, sound silenced, the init service does nothing, a short
press reaches afterpartyd, the web and HTTPS ports closed on the setup access point except 443).

### Not confirmed on a device

- A real erase has not been run on a speaker; the setup access point coming back rests on the vendor's own reset.
- How long the MCU waits before it reports `reset-long`, whether it repeats it while held, and whether a release
  after it sends a short press (that would cancel the countdown, hence "hold until the ring has run down").
- Whether the hook runs while the setup access point is up (dnsmasq starts once `wlan0` is up). Until the hook has
  mounted the stub after power-on, the reset button still runs Harman's reset.
- After the erase Home Assistant still knows the device under the same MAC address and asks for the new key; the docs
  say to delete the old device and add it again.
- The output of `getenv` after an erase (an empty value or "not found"; both count as erased, anything else as
  unreadable).
- That mcu-interface runs the stub on a short press of the reset button as read from its code (no real press has
  been made on the speaker).

## First install over adb: why it stopped

Reported from a first install of v1.0.4 on a freshly flashed Invoke; the same code was still in place:

1. `install.sh` did not push `target.sh` over adb. The hook starts SSH only from there (`ssh_up`), so SSH never came up,
   also after a restart. Port 22 answered all the same: that was the vendor sshd.
2. `boot.sh init` was started over adb. This adbd ends every process of a session when the session ends, `setsid`
   included (tested on the device with a plain `setsid sleep`). The installer now restarts the speaker; dnsmasq then
   starts the hook as on any other start.
3. `ssh ... /bin/reboot` waited for minutes: the speaker goes down without closing the connection. Now with keepalives
   and a time limit, in `uninstall.sh` too.
4. `verify-install.sh` expected a visible Bluetooth adapter although `BLUETOOTH_PAIRING="button"` hides it. It now reads
   the setting, and checks nothing when Bluetooth is switched off.

With `target.sh` in place the firewall would also close port 5555 at the first start, before SSH has proven itself. The
installer therefore creates `adb-install` before the restart; while it exists (and `disable-adb` does not) the port
stays open on the home network only, never on the setup access point. As soon as SSH answers with the right host key,
the installer closes adb, before it transfers the files. Without `adb-install` the port is closed. If SSH does not come
up, the port stays open as on StockRoot, and the installer says so. It does not expire by itself and is not limited to
the installing computer's address: either could shut the owner out for good after a failed first install.

Tests: `first_install_test.sh` (its adb stub no longer brings up SSH from `boot.sh init`, only from a restart with
`target.sh` in place; a hanging reboot connection), `lockdown_test.sh` (5555 with and without `adb-install` and `disable-adb`),
`verify_install_test.sh`. Not yet run on a device.

## Address changes after a restart

On a first install the speaker kept its address over the first restart and got another one after the next. In between,
`dhcp_name` had run for the first time: `busybox udhcpc` sends the MAC as client ID (option 61), the vendor's dhcpcd
sends none (no `clientid` in its configuration or command line). A server that keys leases by client ID then sees two
clients: the lease belongs to the one with the ID, and the one without gets another address at the next boot. The request
now goes out with `-C` (no client ID). This is read from the configuration and the order of events, not from a packet
capture, and not confirmed on a device. A speaker that already has a lease under the old ID may change its
address once more after the update.

The installer no longer depends on the address: `scripts/wait-speaker.sh` looks for the speaker in the same /24 on port 22
and accepts only the host key it had verified before, with a known-hosts file of its own and strict checking, so ssh stops
before the login at any other device.

## Home Assistant pairs by itself, and each speaker has its own name

A new speaker has no ESPHome key and announces that (`api_encryption_supported`, `api_provisioning=zero-psk`). Home
Assistant discovers it, and *Add* sets the key (`src/esphomeapi/pairing.go`). From then on only that key is accepted;
removing the device in Home Assistant clears it. This replaces the allowed address (`voice.allow`, `voice_allow.go`,
`POST /api/voice/ha-address`), the key shown on the web page and the typed room; earlier sections that mention them
describe older versions.

- **Before pairing** a client can only read what the device is and which wake words it knows: no commands, no states, no
  microphone. Whoever is first in the network can add it, as with every ESPHome device without a fixed key. Cost: someone
  already in the network could add a new speaker before its owner does. It would then not be offered in the owner's Home
  Assistant; *Erase all settings* makes it new again.
- **Voice comes on with the first key** (`voiceOn`, `TestVoiceComesOnWhenAdded`), because older versions had it off until it
  was set up. A later key does not switch it on again, and mute is kept.
- **Own host name:** the vendor's is "podium" on every speaker, and records of one speaker led to the address of another.
  See ARCHITECTURE.md, mDNS. The system's host name stays, since vendor programs read it.

The reference for all of this is Home Assistant Voice PE; a difference needs a reason. After *Add*, Home Assistant opens its
own voice wizard for a satellite that can play announcements: update, connection check, wake word, room, assistant. The
update step also covers the few seconds without a connection while the key changes. Every step was run against Home
Assistant 2026.12.3 with a simulated speaker that hears a recorded wake word. The wizard looks for a switch with "mute" in
its name, so *Microphone* (on) became *Mute* (off).

## Spotify in a network with many devices

librespot announces itself through libmdns 0.10.1, which had two faults (`tools/patches/libmdns-busy-network.patch`). It
dropped every query whose list of known answers continues in a second packet, and it never read a packet that arrived right
behind another, but handled the first one again. Its record lives 60 seconds and is renewed by exactly such queries. Compared
in an isolated network: the unpatched version answered 0 of 3 split queries and 0 of 5 that followed another packet, the
patched one all of them; plain queries work in both. The build takes the crate that `Cargo.lock` names, checked by cargo,
and stops if anything but the libmdns entry changes. Not reported upstream yet.

## Wi-Fi setup over Bluetooth

A new speaker offers itself over Bluetooth LE with Improv, the way Home Assistant Voice does: Home Assistant or a phone
finds it, sends the Wi-Fi name and password, and gets "connected" or "unable to connect" (`improv*.go`, `blesetup.sh`).

- **Only in setup mode,** that is while the speaker's own setup network is open (192.168.43.1; the exact address, since phone
  hotspots use the same range). A speaker that knows a Wi-Fi never accepts another one this way, not even while the router is
  off. The Voice PE offers itself again whenever it loses its Wi-Fi.
- **bluetoothd must stay off Low Energy** (`ControllerMode = bredr` in `main.conf`). In dual mode it listens on the same channel
  (ATT) and gets the connection instead of us. That broke the setup on the first new speaker: the package had a bluetoothd
  built before the project was renamed, which looked for `main.conf` in the old folder. `make-release.sh` refuses that now.
- **No press on the speaker.** There was one at first, as on the Voice PE. Home Assistant (`improv_ble`,
  `async_step_authorize`) waits for it without a time limit and only on the connection it has, so a dropped one hangs for
  good. Accepted for it: in setup mode anyone in Bluetooth range can give the speaker a Wi-Fi, as anyone can over the vendor's
  open setup network. The ring twinkles warm white.
- **Listed again after a closed or failed try.** Home Assistant shows a device it has seen again only when something like its
  name changes, so the name alternates between "Afterparty x" and "Afterparty-x" every 45 seconds.
- **The vendor's page may want a touch on the speaker** (reported for `wifi-setup.sh` on a new speaker). The log now names the
  known words of its answer (never the answer itself); what it says in that case is not known yet.
- **Address:** the Wi-Fi address plus 2 in the last byte, set as a random address. Home Assistant derives exactly this one and
  then opens *Add* by itself, if the speaker announces itself within 10 seconds of the answer (so announcements now follow an
  address within 2 seconds). If the chip refuses it, a valid random one; then the speaker waits under discovered devices.
- **The details go to the vendor's setup page** on the speaker, so they end up where the vendor's own setup puts them. They are
  never logged. They cross the air unencrypted once, as with the Voice PE and with the vendor's open setup network, which
  stays as the other way. Networks without a password are not supported this way.
- **Links drop** while the speaker joins, because both share one antenna: the same command again waits for the first one.
- The setup address no longer counts as Wi-Fi for announcements, Spotify and AirPlay, which would have stayed tied to it.

The protocol part comes from a test program that worked on a speaker with Home Assistant's Improv library. The
service has since set up a speaker without a Wi-Fi twice, the second time after "Erase all settings", up to the voice wizard.
Known: after "Erase all settings" the Bluetooth card comes back in Home Assistant only once it has forgotten the speaker
(or restarted), because it ignores an advertisement that never changes. A try to show the state "provisioned" after
joining was taken back because a speaker in setup mode seemed to be off the air with it. That is unproven: the scans ran next
to another scanner on the same computer, and such a second scan later missed a speaker that was there (0 of 2; 5 of 5
alone). Whether that build worked is not known.

## Without a Wi-Fi, Sendspin used up both cores

In setup mode sendspin-player searched for its server without a pause and logged every try. afterpartyd copied all
settings for each log line, only to see whether syslog is on. Measured on a speaker: afterpartyd about one core, the player and its
log filter more than one. Now `sendspin.sh` starts through `afterpartyd -on-wifi`, which waits for an address like
`-own-host` but keeps the host name (Music Assistant should not see a new player), and the log reader asks for the one setting.

## Every feature we keep is an entity

Set up with Home Assistant the web page is off, so what we keep must be reachable there. `service_switches.go`: one switch per
installed service group (`SERVICE_*`, the same path as the web page) and `SSH`. `SSH="off"` ends our dropbear with its
sessions and closes port 22; the vendor's sshd stays blocked. It cannot lock anyone out for good: Home Assistant or *Erase all
settings* turns it on again, a missing config counts as on, disconnecting Home Assistant turns it on, it is on while
`afterpartyd` keeps failing (switch, web page and erase all live in it), and `install.sh`
always writes "on": with "off" in a settings file a first install would have cut its own connection with no way back.
`setting_entities.go`: one table each for switches, numbers and selects (sound, highest volume, ducking, timer on the ring, access
point guard, source rule, wake word sensitivity) and one switch per alarm. No limit is stored as 0 and shown as 100 %. Room correction has
a switch only when there are filters. An unchanged value is not saved again. Decisions from the review:
- *Alarm names:* Home Assistant (2026.12) builds the unique ID from the entity's name, not from our object ID. Two alarms with
  the same time and name therefore get the end of the alarm's own ID in the name; a position would let them swap.
  Known: swapping the times of two alarms in one save swaps their switches too (the switch follows the time it names).
- *Alarm off* also ends that alarm if it rings or is snoozed. Before, a snoozed alarm rang again.
- *Volume of alarms* (`sched_volume.go`): ramp, fade-out, snooze, a second alarm and the sleep timer all change it at the same
  time. One place keeps the volume from before, and only the one that started last may still change it. A volume set by hand
  during a fade-out is replaced by the one from before.
- *Highest volume* applies at once (`EnforceMax` on every "settings" event), also from the web page.
- *Access point switch:* off sets `wifi.stay`. The guard goes on measuring (signal, packet loss) and reconnects a dead link; with
  `enabled` off it did neither.
- *Known:* a new, renamed or moved alarm changes the entity list, so Home Assistant reconnects once, as with radio stations; a
  voice command running at that moment is lost.
Still only on the web page, on purpose: lists, files and passwords; later, if at all: L3 and L4 in TODO.md.

## One card per speaker in Home Assistant

The first real try showed two cards for one speaker: ESPHome and "DLNA Digital Media Renderer". Compared with the discovery
rules of all integrations in Home Assistant 2026.12.3: of what the speaker can announce, only ESPHome, UPnP/DLNA and Cast
make a card. Spotify, AirPlay, Sendspin, Snapcast and the web page do not. Cast was already off; UPnP/DLNA now is too, for
new installs and after *Erase all settings*. The template writes the setting out, so speakers in use keep theirs, and one
without the line keeps the old behavior (`# default: on` in `gmrender.sh`). During setup over Bluetooth there is one card
as well (Improv), which Home Assistant replaces with ESPHome.

## Release signing

Decided on 2026-12-26: releases are signed with the project's own key file, not with hardware keys, because updates come
often. The key is used for nothing else and never goes to CI.

## Voice functions are always announced

Real ESPHome firmware announces its voice functions as fixed values. Ours announced none while the voice assistant was off,
and switched it on only when the key arrived. Home Assistant 2026.12.3 then showed the ordinary name and room page first.
When the satellite appeared some seconds later, it renamed all entities twice ("Error updating entity: Entity not found")
and the voice setup stopped. Reproduced in a real browser with a speaker that had voice saved as off and a name and room
entered on that page. After the fix, that speaker and a new one both go straight to the voice setup, without an error.
Home Assistant's first attempt without encryption after the key was set is its own way of loading the new key.

Compared on 2026-12-26, in a browser, with ESPHome 2026.12.2 built for the PC: its own connection and voice code, stand-ins
only for microphone, player and wake word detection. Each device had its own fresh Home Assistant 2026.12.3 and got the same
clicks. The screens are the same: Add, Submit, Hello, say the wake word twice, area, how to process voice (the test Home
Assistant has no add-ons and ends there). Ours first shows "Checking for updates", because it offers an update entity;
ESPHome without one shows "Your voice assistant is not available" for those five seconds. Not compared: a real Voice PE,
setup over Bluetooth, and a real speaker.

## What survives a restart of afterpartyd

- **Who plays, who is muted or paused** is in `/run/afterparty/sources.json` (`sources_state.go`), so a restart of the speaker
  starts clean. Services with their own events count only while the same process runs; Cast and Bluetooth report again by
  themselves when they reconnect.
- **The volume from before an alarm or sleep fade** is in `alarm-volume.json` until it has been put back. A restart during the
  fade puts it back; the alarm counts as stopped, and the sleep timer is finished. While an alarm rings on, its end does it.
- **Snoozed alarms** wait next to each other (`scheduler.parked`); the next one due is the one shown and stopped.
- **`SSH="off"` stays off even then** (the owner's safety comes before our access). It used to open again when
  afterpartyd kept failing. A speaker whose afterpartyd is broken and whose SSH is off goes back to
  the previous version with five presses of the reset button, otherwise it is recovered over USB.
  Restoring a backup from a time with SSH on keeps it off. Going back to a version older than the switch cannot: it does not
  know the setting. A rollback after `install.sh --config` also brings back the old config with its SSH setting.
- **Spotify or AirPlay that ended during the restart** is noticed when it has no playback device open for 10 seconds.

## The web page as a switch in Home Assistant

Decided: a speaker set up for Home Assistant has its management page off, and Home Assistant can switch it on. If Home
Assistant is gone, *Erase all settings* is the way back; there is no other way in. Done: the switch *Web page*, live
(`web_page.go`). Off closes the ports, open connections, the announcement and the firewall, and stays off after a restart
(`WEB_UI`). Speakers in use keep their page.

`install.sh` asks on a first install (`--ha`, `--solo`). With Home Assistant: page off, no web password made or asked for.
On its own: the connection for Home Assistant is off (`HOME_ASSISTANT="off"`: port closed, not announced), page on, Sendspin
off unless the settings name its server. The web page changes the choice later (`haLink`: `esphome` or `none`); before, its
first-run question about Home Assistant did nothing. An update keeps the choice unless a flag changes it.

After *Erase all settings* the page is open until someone sets its first password. If the speaker is added to Home Assistant
before that, the page goes off, instead of belonging to whoever opens it first.

The generated password is a text sensor, shown only while the page is on and that password counts. It reaches Home Assistant
encrypted, but everyone with an account there can see it, and its history keeps it: a password set on the page is never
shown. Switching the page on never leaves the first password to whoever opens it first. Home
Assistant makes a new password only while a generated one counts, never over one the owner set: whoever is first in the
network can add a speaker that is not in Home Assistant yet, and the page can do more (SSH keys, updates).

On a speaker installed with `--ha` no owner password exists, and until it is added anyone in the network can add it first.
Switching the page on, or *New web page password*, makes one and shows it at once. There was a press on the speaker in
between for the first time; the owner found it in the way, and *New web page password* ignored people silently until then.
Cost: whoever in the network adds a new speaker before its owner does can also open its page. The owner notices, because
adding it then fails for them, and *Erase all settings* takes everything back. Test `TestWebPageFirstTimeShowsPassword`.

## Safe for the owner, and still recoverable

- **SSH is off after the first install.** The installer needs it on while it works and turns it off as its last step, only
  if the check found no problems; `SSH="on"` in an own config file keeps it. Speakers in use keep their setting. Nothing
  turns it on by itself: not a failing afterpartyd, not disconnecting Home Assistant, not *Erase all settings*, not a restored backup.
  Cost if wrong: someone who wants a shell has to flip one switch.
- **Ways back without SSH:** the update watch, the button on the web page, and five presses of the reset button in 10 seconds
  (`bin/reset-press`; needs only the vendor's button handler and a shell). Not yet tried on a speaker: whether the vendor's
  handler passes on presses that quick.
- **The first web password after an erase needs a button press,** so the speaker does not belong to whoever opens the page first.
  One device at a time waits, for a minute; if a second one asks, a press counts for neither. Someone in the network can so
  delay the owner, not take the speaker. A target without buttons skips it.
- **A signed-in browser alone is not enough** for SSH, SSH keys, restoring a backup and changing the password: sessions last
  30 days. Turning SSH off and removing keys ask nothing.
- **The first install keeps no rollback copy.** It held no old version, only "delete everything", and would have locked the owner
  out. A first install that was interrupted and run again turns SSH off as well (marker `first-install`).
- **Left as it is:** a new version that crashes only every 3.5 to 10 minutes is still confirmed. Going back after two crashes
  would also react to the restarts `install.sh` causes itself.

## Mic button: one mute, the vendor's

- Recorded on a speaker: one press sends one `com.harman.test.inputEvent ["micmute", "0"]`. `audio-ui` then flips the ALSA
  switch `mic` on card 0, **off = muted**, and creates or removes `/data/audio-ui/mucmute` (sic), from which it restores the
  mute after a restart. `afterparty_mic` passes through neither, so we kept recording while the speaker was muted.
- `audio-ui` has no call to set that mute and no event for it. So after each press ours takes its state (`mic_follow.go`),
  whatever else the press did. Only file and switch together turn the microphone on; unreadable means off.
- Home Assistant and the web page change only ours. The next press then takes the vendor's state again, so it can take a
  second press to get the one wanted; the light shows ours.
- Ours is saved and survives a restart. Muted on the speaker when we start, or when the connection to `audio-ui` comes back,
  turns ours off (at the start before the first recording); not muted never turns it on. Saving the voice settings or
  restoring a backup can turn the microphone off, never on.

## Protecting the speaker, as of v1.1.0

The changes are in the changelog. Why some things are the way they are now:

- **The microphone is protected by the device node** (`mic_private` in `targets/invoke/target.sh`): the vendor's udev rules make
  everything in `/dev/snd` 0777. Only the capture nodes become 0600 root; `dsnoop` opens the node again in every program that
  joins, so this covers the shared input too. Only programs of ours that run as root record.
- **The Bluetooth agent decides, not only the adapter's "pairable".** A device that asks for no lasting bond reaches the agent
  even while the adapter is not pairable. `JustWorksRepairing = confirm` leaves pairing again to the agent too.
- **`no_new_privs` for afterpartyd and castrecv as a whole**, set for every thread at the start. The vendor's system has setuid
  programs; root itself loses nothing by it.
- **No unsigned way to an update for the project's own address.** A custom release address in GitHub's format still works; the
  package there needs the signature as well.
- **`tools/recipe.sh`**: programs built from other projects are checked by the content of their build script, not by date: a
  fresh clone gives every file a new date.

Known and left, with the reason:

- *First come, first served* when adding to Home Assistant: a button press there would break the one-click setup. `--solo` closes it.
- Players run as root while the output is a Bluetooth speaker: changing that needs a test with one.
- The web page speaks plain HTTP by default: a self-made certificate warns in every browser. HTTPS is one switch away.
- A page on the internet could keep the login locked through the owner's own browser (DNS rebinding); it learns nothing by it.
- Mute can be lifted by the owner's web page or an API key with full access, and by a press that snoozes an alarm: the press
  belongs to the vendor's software.
