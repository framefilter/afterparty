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
- **Updates read the package once and keep only what changes.** Download, web upload and `-update-file` stream the
  package through one pass: the checksum covers every byte read, and while reading, each file is compared with the
  installed one; only differing files (plus `VERSION` and `.remove`) are written to the stage, after a space check per
  file. `apply-update.sh` gets the stage only if the checksum matches the signature; otherwise the stage is removed.
  The signature, device and version are checked before reading. Why: the private copy of the previous round cost the
  package size on `/data` (26 MB of about 51 MB free), leaving about 17 MB for changed files; a release that touches
  afterpartyd and sendspin would have been refused everywhere. The swap-proof guarantee stays: what is staged is
  exactly what was hashed, whatever happens to the source meanwhile. Cost: a package that turns out to be modified is
  noticed only at the end of the read (the stage is then discarded).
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
- **A new password ends every login, however it is set.** Sessions were stored without any tie to the password, so
  `scripts/set-web-password.sh` (which promised "existing logins end") kept them for up to 30 days, and restoring a
  backup brought its old sessions back. The session file now carries a tag derived from the password hash; on start
  a file with another tag, or in the old format, is discarded (everyone signs in once after this update). Backups
  no longer contain `sessions.json`, and one in an older backup is skipped on restore. Tests:
  `TestSessionsEndOnOutOfBandPasswordReset`, `TestRestoreBringsNoSessions` (both failed before).
  package's checksum list (`lib/afterparty-manifest.sha256`: sha256, mode and path of every file, new in every
  package; under `lib/` because older afterpartyd only unpacks known paths) is replaced by a root-owned copy
  (copied, checked, then renamed into place) with the mode from the list, masked to 0755: never setuid, setgid or
  sticky, whatever the foreign file had. The list itself counts only if it and `lib/` are root-owned, not writable by
  others and confirmed via `cd -P`; otherwise everything foreign is quarantined. Anything else is moved aside into
  `.afterparty-refused.*` and logged. Root cause: packages already named root as owner (`make-release.sh`, now
  tested in `tests/release_stale_test.sh`); `install.sh` now does too and extracts with busybox `tar -o` on the
  speaker (`--no-same-owner`; checked on the device: without it busybox keeps uid 1000, with it root). No file is ever changed through its path:
  one address get 5 checks, not 30. Locks are per address (IPv6 per /56). There is no lock across all addresses (the
  first version had one; anyone on the network could have locked the owner out); instead all checks share a brake:
  10 at once, then one a second, the rest wait. A full address list (1024) evicts the oldest unlocked entry, never a
  locked one. If all are locked, new addresses share one entry ("overflow"): counted and logged, never locked, braked
  to one check per 10 s with at most 3 queued (30 s ahead); beyond that an immediate 429 with Retry-After, so a
  flood cannot push the queue hours ahead and the owner gets in within seconds once it pauses. This is a deliberate
  trade-off (owner availability over a hard stop; 6 guesses a minute bound brute force); on the Invoke the firewall
  admits only the LAN /24, fewer addresses than the list holds, so the list cannot fill there.
  The web servers got read and idle timeouts (no write timeout: the event stream stays open). Connections are capped at 8 per
  `TestLoginFailuresBounded` (failed on both earlier versions), `TestLoginOverflowBrakesOnly`, `TestLoginGuessBrake`,
  `TestLoginSaturatedStrictBrake`, `TestWebServerLimits`,
  `TestWebConnLimitsPerIP`.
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

