Afterparty started from Leuchtfeuer v1.0.4 by shrippen (see "Where this comes from" in the README). This file records
| Redesign the web interface | Own small design system (`web/app.css`, `docs/web-ui-design.md`) instead of the vendored Kante kit and its fonts: grouped navigation (sidebar, phone bottom bar with menu sheet), a home page with the volume as the light ring and one row of connection tiles, confirm dialog for destructive actions, advanced settings folded, light and dark theme. Web assets 1.81 MB → ~0.25 MB raw. Pre-login paths: `/kante/*` gone, `/boot.js` added. Service scripts name their title in English too (`# title-en:`, sent as `titleEn`); btagent writes the pairing window length into its state (`window`, seconds), so the button shows the real duration. The original's rule to build every interface from Kante does not apply to this fork; `docs/web-ui-design.md` is its own spec. |
| Simplify the web interface | Six sections (Home, Listen, Speaker, Home Assistant, Network, System) with anchored parts instead of 15 pages; old `#/…` routes redirect to the same part. Explanations moved behind `?` buttons that open a native popover (no script fallback; without `popover` the text shows inline). The Home Assistant section follows the connection mode: with ESPHome, what does not apply there (API keys, MQTT, Wyoming port, listening mode, wake-word slots) sits in one "Other ways to connect" disclosure, and an ESPHome API that is not running shows as a warning with its reason. A first-run card on Home (password, connection, name and room) replaces the setup page. Services moved from Home to System; Home keeps a "Problems" tile. A calm notice for browsers that lack what the page needs. `GET /api/settings` reports `homeAssistant.tokenSet` (never the token), and the page asks for Home Assistant entity lists only when address and token are stored (before, it got a 400 and the browser logged an error). Tests: control and help-text inventory against the old UI, routes and mode hiding, real browser engines (`tests/browsers/run.sh`). Web assets stay within the size budget. |
6. **Sendspin volume**: decided, mapped as an option. `SENDSPIN_VOLUME="speaker"` makes Music Assistant's volume and
   mute the speaker's own (one value for the knob, Home Assistant, Music Assistant and Sendspin; section "Sendspin
   volume is the speaker's volume"). The default stays upstream's: a separate software volume in the player.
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
- **Dropped.** The original's `.gitea/` workflows (a PR reviewer for its Gitea, inert on GitHub); push CI on other
  branches (open a pull request or start CI by hand); the `setup-go`/`setup-node`/`setup-python` steps.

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
| sendspin-cli (sendspin-cpp-cli) with sendspin-cpp and its libraries, gcc/binutils/cmake for its build | **Not decided.** `tools/sendspin-cpp.versions` holds every tag with its commit and every tool archive with its checksum; see *sendspin-cpp-cli: build and versions* | Option A: stay on the recorded release until someone bumps it | Option A is reproducible and every update is a deliberate step; option B (bump to the newest release before each release) gets fixes sooner but can break the build on a new upstream release, which then stops the build until the patches are updated |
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

- **Detection decision exactly as ESPHome's micro_wake_word:** integer cutoff `int(cutoff*255)`, sum of the window
  above cutoff × window, window starting from zeros, a 1 s pause after start and after a hit that only runs while the
  probability is below the cutoff. The third round compared the mean against cutoff/256, which was slightly stricter
  and missed borderline words.
- **Wake word models follow the newest version (owner's decision).** `tools/build-wake-models.sh` (run by `build.sh`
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
  source (upstream) would show "not signed with this speaker's update key" for every new upstream release. Cost: no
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
- **The vendor's `serviceport` init service is stopped at boot** (`stop serviceport` in `target_init`;
  `SERVICEPORT="on"` keeps it; `start serviceport` brings it back until the next boot). It runs `ifconfig` for a
  wired factory service port once a second, forking three processes each time, on a speaker that has no such port in
  use. The rest of the vendor stack stays: it is needed (light ring, buttons, audio) or unknown, and memory is ample.
- **Plain API errors and the signing tool are English** (`http.Error` texts such as "POST required", all `relsign`
  messages). The language scan now also checks `http.Error` and the `relsign` module. Why: these texts reach logs,
  scripts and (for signature errors) the update path, where the rest is English since the fifth round.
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
  `TestOutputKeeperStopReleases`, `TestOutputKeepInvoke` failed before (did not compile).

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

- **Service:** `services/sendspin.sh` starts sendspin-cli when `SENDSPIN_SERVER` is set; with
  `SENDSPIN_CLIENT="go"` in the config, without `SENDSPIN_SERVER` (sendspin-cli is built without mDNS, sendspin-go
  finds the server itself) or without the binary it starts sendspin-go as before. Both binaries ship in the
  package, so going back is one config line. `# requires:` accepts `a|b` for this (one of them is enough; test in
  `tests/hook_test.sh`). sendspin-cli keeps its keys in `$D/sendspin-cli` (new on every device, nothing of the
  trial), logs with `-f /proc/self/fd/2` (UTC timestamps; without a log file it would print the pairing token, a secret,
  to stdout and so into `log/sendspin.log`; through stderr the dmix filter of `alsa-quiet` still applies), runs at
  log level info, `--no-control`, `--release-device`, `--allow-unpaired`. Test `tests/sendspin_service_test.sh`.
- **A switch gives a second player in Music Assistant, once (merge by hand):** the client ID of sendspin-cli
  comes from its key, so it differs from the old client's. Music Assistant 2.11 tags every Sendspin protocol with
  the client ID as UUID, and a UUID that differs within one protocol domain rules a match out. The old protocol
  stays stored on the speaker's player while it is away, so the new client matches no player and becomes a second
  player with the same name (and a second Home Assistant device), also when it connects long after the old one left (seen on the
  test speaker after a 200 s wait). The upgrade from sendspin-go does the same. One-time fix in Music Assistant, over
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
  Clang 19; UBSan stays silent, `-fno-tree-sra` or `-fno-ipa-modref` hides it. The device's cross gcc 14.4 (armhf)
  gets it right at -O3 (format tests and the reduced case pass under qemu), so it is fixed by 14.4 or specific to
  x86_64; -O2 stays regardless. So it looks like a compiler bug,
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
  logged. Offered only while sendspin-cli is the player (`SENDSPIN_SERVER` set, not `SENDSPIN_CLIENT="go"`,
  Sendspin service on); otherwise the status is "disabled". While sendspin-cli is not up the client ID is empty
  and the token "not ready"; Home Assistant asks again with backoff. Tests `TestCapabilitiesAndPairingToken`,
  `TestESPHomeSendspinPairing`, `TestESPHomeSendspinNotRunning` and the aioesphomeapi run
  (`tests/esphome/device_client.py`) failed before. `--allow-unpaired` stays the default (servers without Home
  Assistant); `SENDSPIN_UNPAIRED="off"` in the config drops it, so only a paired server plays. Tested on the
  speaker: without the option Music Assistant, paired through Home Assistant, connected as "paired" and streamed;
  the line "Provisioned Sendspin Pairing PSK" in the log shows only the PSK's public ID. The CLI's
## Sendspin volume is the speaker's volume (option)

- **Why:** with Cast on, Music Assistant controlled the speaker's player volume through Chromecast, i.e. the speaker's
  own volume, and left sendspin-cli's software gain at its default of 100. With Cast off, Music Assistant's volume
  and mute control (`native`) fell to the Sendspin protocol: the same slider became sendspin-cli's software gain on
  top of the speaker's volume (37 % gain on a speaker set to 37: about 8.6 dB quieter), the knob was no longer seen
  by Music Assistant, and the gain was stored in sendspin-cli's state file. Found on the speaker, Cast turned back on.
- **As built:** `SENDSPIN_VOLUME="speaker"` in the config (default: unset, upstream behaviour). `services/sendspin.sh`
  then starts sendspin-cli with `--external-volume` (`tools/patches/sendspin-cli-external-volume.patch`): the sink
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
  "SENDSPIN_VOLUME=speaker: --external-volume". The option bitmask of sendspin-cli's parser was full (32 options),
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
## Updates from Home Assistant, modelled on TECHO5
  speaker; until the clock is confirmed (the daemon's own SNTP measurement within 2 s), the install waits and tries
  again later in the window (as built: a failed measurement is repeated after a minute, and the name lookup has
  its own 10 s limit, because the first lookup after a service restart took about 6 s on the speaker and the
  night was skipped as "clock not synced").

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
  pairing token as that same user, so root never parses the de-privileged process's output itself. Opt-in, empty = root as before: a wrong
  number on another device must not cost the alarm sound. If the copy cannot be made, that playback runs as root
  and the log says so (an alarm that rings beats one that is safe and silent). No `RLIMIT_AS`: the decode memory
  cap comes with the WAV/decoder fixes. Tests: `TestRunAsArgs`, `TestMediaWithoutRoot`, `TestMediaGstSites`, the
  `SENDSPIN_UID` checks in `tests/sendspin_service_test.sh`, `TestSendspinCtlSockChecked`,
  `TestSendspinCtlReplyBounded`, `TestSendspinCtlDropsRoot`, `TestSendspinCtlPeerChecked` (all failed before).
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
  trade-off (owner availability over a hard stop; 6 guesses a minute bound brute force); on the Invoke the firewall
  admits only the LAN /24, fewer addresses than the list holds, so the list cannot fill there.
  The web servers got read and idle timeouts (no write timeout: the event stream stays open). Connections are capped at 8 per
  address and 64 in all; when all are taken, the oldest idle or not-signed-in connection is closed for the new one,
  and connections that never signed in are closed after 10 s idle. Tests: `TestLoginConcurrentGuessesCounted`,
  `TestLoginFailuresBounded` (failed on both earlier versions), `TestLoginOverflowBrakesOnly`, `TestLoginGuessBrake`,
  `TestLoginSaturatedStrictBrake`, `TestWebServerLimits`,
  `TestWebConnLimitsPerIP`.
- **One update at a time, an interrupted one undone (SEC-8, REL-6, REL-7).** `apply-update.sh` takes a lock in `/run`
  (with the holder's pid; a dead holder's lock is taken over). afterpartyd takes the same lock before unpacking (web,
  upload, `-update-file`) and hands it to the script. Upload and rollback refuse while an update runs, and the hook's
  10-minute watch does not roll back during one. Before replacing files the script writes and syncs
  `update-applying`; if a power cut leaves it behind, the hook restores the previous version at the next start.
  Tests: `tests/update_lock_test.sh` (all seven checks failed before), `TestUpdateLockExclusive`,
  `TestUploadRefusedWhileBusy`.
- **castrecv bounds (SEC-9).** Frames above 128 KiB are refused before allocation (senders send at most 64 KiB; the
  existing test uses 70000 bytes), an accept error no longer ends the process, at most 4 connections per address and
  16 in all; when full, the oldest connection without CONNECT gives way, and before CONNECT a sender has 10 s per
  message instead of 30. The info servers have short timeouts. Cast stays off by default. Tests: `TestReadFrameCap`,
  `TestServeSurvivesAndCapsConnections`.
- The Go tests for SEC-7, SEC-8 and SEC-9 named new functions and constants, so before the change they did not build
  rather than fail an assertion.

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
  entity ids. Changed: the ESPHome node name becomes `afterparty-<last six MAC digits>` on every speaker. Home
  Assistant 2026.12 accepts that without a repair: it connects by address, the MAC still matches, and it stores the
  new name. The update entity's title reads "Afterparty …"; peer discovery uses `_afterparty._tcp`; MQTT ids, the
  default device name (empty `DEVICE_NAME`) and the integration's domain are `afterparty`.
  dnsmasq reads the old name-server paths until it restarts. `migrate.sh dnsmasq-start` (dnsmasq itself starting
  `boot.sh`) removes them one dnsmasq start later than needed: the state at that moment does not say what this
  dnsmasq read (it may have read the old `dnsmasq.conf` just before a concurrent install or update finished the
  move, and would keep using the old paths, which someone could then take over). So the first start after the move,
  with no old path left in `dnsmasq.conf`, only leaves a marker (`/data/afterparty/.links-drop-next`); the next start
  of dnsmasq necessarily began after it and read the new paths, and removes the links: only links of ours that point
  at the matching new directory. In `/run`, the old heartbeat names stay links for the watchdog feeder that
- **Leak check:** a new rule `name` reports the former name (any case) in any line or file name without an exception.
  The exceptions cover the thanks, upstream links, upstream history and the transition code above. The private
  pattern and exception files moved to `~/.config/afterparty/`.
  links removed only at the second dnsmasq start after the move and only ours, the race with a concurrent move), `tests/rename_update_test.sh` (update refused on the old

