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
