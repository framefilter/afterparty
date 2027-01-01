# Afterparty web API

The web interface of a speaker (`afterpartyd`, port 80 or `WEB_PORT`; 443 with `WEB_TLS="on"`) is a JSON API. Everything the
interface can do, scripts, other Afterparty speakers and Prometheus can do through it as well. Home Assistant connects
over the ESPHome native API instead (`haLink` below).

## Access

| Way | How | Allowed |
|---|---|---|
| Session | `POST /api/login {"password": "..."}` sets the cookie `afterparty_session` (HttpOnly, SameSite=Strict, 30 days) | everything |
| API key | header `Authorization: Bearer lf_<64 hex>`; create one in the web interface in the **Home Assistant** section (card *API keys*) | `/api/*` and `/metrics`, except access management |
| API key, scope `read` | as above | only `GET`/`HEAD` of `/metrics`, `/api/status` and `/api/settings`, the last two in a reduced view built from an allow-list (volume, state, names, times, numbers; no addresses, hosts, network names, place, credentials or content of private sources); everything else `403` |

- Keys are shown once when they are created. The speaker stores only their SHA-256 (`/data/afterparty/tokens.json`).
- Access management needs a session and never works with a key. This covers API keys (`/api/tokens*`), SSH keys
  (`/api/confirm`, `/api/ssh`, `/api/ssh-keys*`), other speakers (`/api/peers*`), the device section with the web password
  (`PUT /api/settings/device`), backup and restore.
- Credentials for other services, the microphone and updates need a session too: `PUT /api/settings/homeAssistant`,
  `.../haLink`, `.../voice`, `.../update`, `GET /api/esphome/key`, `POST /api/ha/test`, `/api/update/upload` and `/api/update/rollback`. A stolen
  key can then neither redirect the Home Assistant token, nor read the ESPHome key, nor point the voice assistant at another microphone or room,
  nor roll back an update. Copying settings to other speakers leaves out `homeAssistant` for the same reason.
- Also session only, because they reveal addresses, names or private content, search the network or use the
  microphone: `PUT /api/settings/https`, `PUT /api/settings/syslog`, `GET /api/diag`, the logs (`/api/logs*`),
  `GET /api/audio/level`, `GET /api/briefing/preview`, `POST /api/briefing/check-calendar`, `GET /api/ha/options`,
  `GET /api/discover`, `GET /api/wifi/scan`, `POST /api/voice/ha-address`, `/api/voice/wake-test` and the wake word
  models (`/api/voice/wake-words/…`).
- `POST /api/login {"password"}` and `POST /api/logout` (ends the session) never accept a key, nor does
  `/api/first-password` (below).
- **Cross-origin protection:** a request with a session cookie that changes something (`POST`, `PUT`) must come from
  the speaker's own page. The `Origin` (or `Referer`) host must match `Host`; otherwise the answer is `403`. Requests
  with an API key carry no cookie and are not checked.
- **Security headers:** every response carries a strict `Content-Security-Policy`, `X-Frame-Options: DENY`,
  `X-Content-Type-Options: nosniff`, `Referrer-Policy: same-origin` and a `Permissions-Policy` that grants the
  microphone only to the page itself (for room measurement).

**Errors:** status `400`, `401`, `403` or `5xx` with `{"error": "Meldung", "errorEn": "message"}`: `error` is
German, `errorEn` English. Status fields carrying a message have an English companion with the suffix `En`
(`error`/`errorEn`, `message`/`messageEn`, `log`/`logEn`); without a translation both hold the same text.

**Successful actions:** `{"ok": true}`.

```sh
curl -H "Authorization: Bearer $KEY" http://speaker.lan:8080/api/status
curl -H "Authorization: Bearer $KEY" -H 'Content-Type: application/json' -d '{"volume":30}' http://speaker.lan:8080/api/volume
```

## Status and live events

### `GET /api/status`

| Field | Meaning |
|---|---|
| `name`, `version` | device name, installed version |
| `volume`, `muted`, `volumeKnown` | volume 0-100, mute; on the Invoke from the vendor `audio-ui` (`volumeKnown` is false until it has answered) |
| `device` | the target: `{id, model, capabilities[], link, linkOK}`. `capabilities` lists the extensions this device has: `buttons`, `ring` (light ring), `vendorSounds`, `vendorVolume`; `link` names the vendor software afterpartyd talks to (`""` = none). Clients should hide what is missing. |
| `wamp` | same as `device.linkOK` (kept for older clients) |
| `output` | chosen output of the sound chain: `{id: "default"\|"card:<n>"\|"bt:<MAC>", name, ok}`; `ok` is false while a Bluetooth speaker is not connected |
| `player` | the speaker's own player: `{kind, name, state, title}`; `kind` is `radio`, `alarm`, `timer`, `briefing` or `""`; `state` is `idle`, `buffering`, `playing` or `reconnecting` |
| `sources` | sources that are playing or paused, playing first: `[{name, state, title, artist, album, since, muted}]`. Names: `spotify upnp cast airplay bluetooth sendspin tidal snapcast radio alarm announce briefing measure`. `muted` means paused because another source took over |
| `activeSource` | the source in front (`""` = none) |
| `alarm` | `{active, name, state: ringing\|snoozed\|idle, snoozeUntil}` |
| `nextAlarm`, `nextAlarmName` | next alarm (RFC 3339) |
| `timers` | `[{id, name, remaining, total}]` (seconds); timers set by voice in Home Assistant appear here too and ring like any timer |
| `sleepSecs` | time left on the sleep timer, 0 = off |
| `wifi` | `{ssid, bssid, freq, rssi, linkMbps, state, gateway, lossPct, rttMs, probe, txFailPct, beaconLossPct, good, lastCheck, lastAction, lastActionEn, log[], logEn[]}`; `lossPct`/`rttMs` come from the router check (`probe`: `arp`, `ping` only without arping, `paused` while the router ignores the check although the radio link is fine); `txFailPct`/`beaconLossPct` from the radio link (-1 = unknown) |
| `sys` | `{tempC, uptimeSecs, load1, memTotalMB, memFreeMB, dataFreeMB, dataSizeMB, services[]}`; each service is `{name, title, group, process, ports, requires, running, enabled, missing, fails, restarts, waitSecs, failing}`; `missing`: a program from `requires` is not installed |
| `bluetooth`, `btMode` | pairing window `{open, until, window}` (`until` Unix time, `window` its length in seconds); `button` or `always` |
| `clock` | `{offsetMs, checked, server, lastSync, synced, error, errorEn, noNtpTool}` |
| `update` | `{current, latest, name, notes, releaseUrl, channel, available, keySet, keyMismatch, checkOff, busy, pending, rolledBack, status, message, messageEn}`; `channel` is the release channel of the manifest (`""` = plain release API), `keyMismatch`: a newer version exists but is not signed for `UPDATE_PUBKEY` (not offered), `checkOff`: the release page is not asked (`UPDATE_CHECK` not `on`), `status`: result of the last automatic check or installation |
| `voice` | voice assistant (`streaming`: sound goes to Home Assistant; `local`: the microphone only listens for the wake word on the speaker): `{enabled, connected, state: off\|idle\|listening\|thinking\|speaking, streaming, local, lastHeard, lastAnswer, error, errorEn, muted, wakeTest?}`; `wakeTest` while a wake word test runs (`POST /api/voice/wake-test`) |
| `esphome` | ESPHome native API (see `haLink`): `{on, connected, paired, port, node, error?, errorEn?}`; `paired`: added to Home Assistant (it has set a key) |
| `briefing` | a briefing is playing |
| `https` | `{mode, domain, state: obtaining\|ok\|error, error, errorEn, issuer, notAfter, staging, fingerprint}` (Let's Encrypt: state of the certificate; `fingerprint`: SHA-256 of the own certificate) |
| `viz`, `buttons`, `now`, `timezone`, `webDefaultPassword`, `demo` | further state for the web interface |

### `GET /api/events`

Server-Sent Events.

- **`status`:** the full status as above. Sent on every change (volume, source, alarm, timer, settings ...) and
  otherwise every 10 s.
- **`settings`:** `{"changed": true}`. Read `/api/settings` again.

Works with a session or an API key (browsers send the cookie; other clients send the `Authorization` header).

### `GET /metrics`

Prometheus text format. Example `prometheus.yml`:

```yaml
scrape_configs:
  - job_name: afterparty
    authorization: { credentials: lf_... }   # key with scope "read"
    static_configs: [{ targets: ["speaker.lan:8080"] }]
```

The metrics, all prefixed `afterparty_`:

- `info{version,name}`
- `uptime_seconds`
- `temperature_celsius`
- `load1`
- `memory_total_bytes`, `memory_available_bytes`
- `data_free_bytes`
- `cpu_seconds_total{mode}`
- `wifi_rssi_dbm`, `wifi_loss_percent`, `wifi_rtt_seconds`, `wifi_tx_fail_percent`, `wifi_good`
- `volume_percent`, `muted`
- `wamp_connected`
- `clock_offset_seconds`
- `service_enabled|up|failures{service}`
- `service_restarts_total{service}`
- `source_playing{source}`: one series per source name (see `sources` above, including `briefing` and `measure`)
- `audio_underruns_total{service}`: lines with "underrun"/"xrun" in the logs since afterpartyd started
- `log_lines_total{service}`
- `next_alarm_timestamp_seconds`
- `sleep_timer_seconds`

## Playback and control

| Request | Body | |
|---|---|---|
| `POST /api/volume` | `{"volume": 0-100}` or `{"delta": -5}` | |
| `POST /api/mute` | `{"muted": true}` | |
| `POST /api/radio/play` | `{"index": 0}` | station from the list (`settings.radio`) |
| `POST /api/radio/url` | `{"name": "...", "url": "https://...", "uuid": ""}` | play any stream as web radio without saving it (Home Assistant, preview in the station search) |
| `POST /api/radio/stop` | `{}` | stops the player (and a running briefing) |
| `GET /api/radio/search?q=jazz&country=DE` | | station directory radio-browser.info: `[{stationuuid, name, url, countrycode, codec, bitrate, tags, votes}]` |
| `POST /api/announce` | `{"url": "https://..."}` or `{"tone": "chime\|bell\|beep"}`, optional `volume` (%), `name` | over the music, which is lowered meanwhile |
| `POST /api/action` | `{"action": "..."}` | see below |
| `POST /api/sleep` | `{"minutes": 30}` (0 = off) | |
| `POST /api/alarm/stop`, `/api/alarm/snooze` | `{}` | |
| `POST /api/alarms/skip` | `{"id": "...", "skip": true}` | skip an alarm's next date once (or undo the skip) |
| `POST /api/timers` | `{"name": "Tea", "seconds": 240}` | |
| `POST /api/timers/cancel` | `{"id": "..."}` (`"*"` = all) | |
| `POST /api/bluetooth/pairing` | `{"action": "open\|close\|toggle"}` | |
| `POST /api/bluetooth/control` | `{"action": "play\|pause\|stop\|next\|previous"}` | the connected phone (AVRCP) |
| `POST /api/briefing/start`, `/api/briefing/stop` | `{}` | |
| `GET /api/briefing/preview` | | the texts and audio addresses of the briefing right now: `[{type, text, audio, error, errorEn}]` |
| `POST /api/voice/listen` | `{}` | voice assistant: listen now (push-to-talk) |
| `POST /api/voice/mute` | `{"muted": true}` | voice assistant: microphone off (`true`) or on (`false`); sets the state, unlike the toggle action `voice_mute` |
| `GET /api/voice/wake-words` | | wake words for mode `local`: `{models [{name, phrase, languages, author, website, source: builtin\|user\|ha, hidden, size, error, warning, cutoff, window, …}], offered, slots, active, off, problem, count, maxCount, bytes, maxBytes}` (`slots`: the chosen words, at most 2) |
| `POST /api/voice/wake-words/upload` | multipart `model` (.tflite, at most 512 KB) with `manifest` (.json) or the fields `phrase`, `cutoff`, `window` | add an own wake word model; session only, like the routes below. `warning`/`warningDe` (also in the list): cutoff below 0.95 or window below 5, with the recommended 0.97 and 5; the model still works |
| `POST /api/voice/wake-words/fetch` | `{"url": "…/name.json", "sha256": "…"}` | fetch a model from its description |
| `DELETE /api/voice/wake-words/<name>`; `PUT …/<name>/hidden {"hidden": true}`; `POST …/<name>/check`, `…/<name>/test` | | delete an own model; hide a built-in one; check it again; a 20 s trial |
| `POST /api/voice/wake-test` | `{"words": [...], "minutes": 30, "chime": false}` (`DELETE` ends it) | wake word test mode for up to two words; progress in `voice.wakeTest` |
| `POST /api/measure/start` | `{"seconds": 12}` (3-40) | pink noise for room measurement, sound neutral, other sources paused |
| `POST /api/measure/stop` | `{}` | |

**Actions:** use these with `/api/action`, as button mappings and from Home Assistant:

| Action | What it does |
|---|---|
| `none` | nothing |
| `smart` | snooze a ringing alarm or end a ringing timer, otherwise the microphone off or on (without the voice assistant: mute the sound) |
| `mute_toggle`, `volume_up`, `volume_down` | mute and volume |
| `radio_toggle`, `radio_next` | radio on/off, next station |
| `radio_1` … `radio_5` | play favourite station 1 to 5 |
| `alarm_stop`, `alarm_snooze` | alarm |
| `timer_dismiss`, `timers_cancel` | end a ringing timer, cancel all timers |
| `stop_all` | stop everything |
| `bt_pairing` | open or close the Bluetooth pairing window |
| `sleep_toggle` | sleep timer 30 min on/off |
| `chime` | play the chime |
| `briefing` | play the briefing |
| `voice` | voice assistant: listen now |
| `voice_mute` | voice assistant: toggle the microphone (to set a state, use `POST /api/voice/mute`). A key with full access can do this too |

**Buttons:** a button can also have the press types `double` and `triple`. Once one of them is mapped, a short press
waits 450 ms for more presses.

## Output (sound card, Bluetooth speaker)

Where the sound chain plays: the device's built-in output (`default`), another sound card (`card:<n>`, from
`/proc/asound/cards`) or a paired Bluetooth speaker (`bt:<MAC>`, A2DP source through bluez-alsa). Device-specific, not
part of the copyable settings sections.

| Request | Body / answer |
|---|---|
| `GET /api/outputs` | `{current, outputs[{id, kind: default\|card\|bluetooth, name, available, current}], bluetooth: {available, scanning, busy, error, errorEn, devices[{addr, name, paired, connected, rssi}]}}`. `bluetooth.available` is false while the Bluetooth agent is off. Only paired speakers appear in `outputs`. |
| `PUT /api/outputs` | `{"id": "default"\|"card:1"\|"bt:AA:BB:CC:DD:EE:FF"}`: switch (the answer is the new listing). Writes `output.conf`, stops the speaker's own playback and restarts the audio services (they read the ALSA configuration at start). |
| `POST /api/outputs/bluetooth` | `{"action": "scan"\|"stop"\|"connect"\|"disconnect"\|"forget", "addr": "AA:BB:…"}`. `scan` looks for 30 s; `connect` pairs first if needed. Poll `GET /api/outputs` for the result (`error`, `busy`). |

## Settings

`GET /api/settings` returns `{settings, device, actions, sourceNames, services, groups, podcasts,
copySections, buttonNames, version}`. `settings.setupDone` is false only on a fresh installation (the web interface then shows its setup card); `services[].uses` lists the config keys a service reads only at start (`DEVICE_NAME`, `SENDSPIN_SERVER`). Secrets come back empty: the MQTT password, the Home Assistant token and the keys of other
speakers. `settings.homeAssistant.tokenSet` says whether a token is stored (never the token).

`PUT /api/settings/<section>` replaces one section. Sending a secret empty keeps the stored one.

| Section | Content |
|---|---|
| `radio` | `[{name, url, uuid?}]` |
| `alarms` | `[{id, name, time "07:30", days [0-6], enabled, source "tone"\|"radio:<n>"\|"url:<address>"\|"briefing", volume, rampSecs, snoozeMin, maxMins, sunriseMin, fadeOutSecs, skipDate}]`. If a stream does not start within 15 s or ends early, the built-in alarm tone rings. |
| `buttons` | `{"<button>": {"short\|long\|double\|triple\|<value>": "<action>"}}` |
| `sources` | `{policy "last"\|"mix", max, duckDB, limits {"<source>": {max, start, trimDB}}}`. `trimDB` (0-20) permanently lowers a source to even out loudness. |
| `eq` | `{bass, treble, loudness, night, roomOn, room [{hz, db, q}]}`, room filters: up to 6, -15…+6 dB, Q 0.3…10 |
| `viz` | light ring `{mode, color, rgb, brightness, rotate, timerRing}` (only meaningful with capability `ring`) |
| `briefing` | `{lang "en"\|"de" (default and fallback `en`), place, lat, lon, units ""\|"metric"\|"imperial" (weather in °C and km/h, or °F and mph; empty = metric), clock ""\|"12"\|"24" (spoken time; empty = by language: English 12, German 24 hours), items [{type, on, name, url, days, text}], then ""\|"radio:<n>", tts ""\|"ha"\|"url", ttsUrl}`. Item types: `greeting weather calendar podcast ha text`; items of the removed types `warnings` and `pollen` are dropped without an error. With an API key the `ha` templates and `tts`/`ttsUrl` must stay as they are (only a session changes them, since templates run with the Home Assistant admin token); the rest can change. |
| `haLink` | `{link "esphome"}`: how Home Assistant connects. There is only `esphome`: Home Assistant's own ESPHome integration over the ESPHome native API (port 6053, Noise encryption only). A new speaker has no key; Home Assistant sets it when the speaker is added, and from then on only that key is accepted. `GET /api/esphome/key` → `{key, node, port}` returns it (session only; empty until then). `legacy` (the removed integration and Wyoming) is still accepted for one release and stored as `esphome`. |
| `homeAssistant` | `{url, token, ttsEngine, link}` (`link` is always `esphome`). Used by the briefing for speech (`/api/tts_get_url`) and templates (`/api/template`, admin token). An empty `token` keeps the stored one only if `url` (including the scheme) stays the same; a new address without a token clears it. Recommended: the token of a separate Home Assistant user without admin rights (speech works; templates and the selection lists need admin). |
| `voice` | `{enabled, mic "afterparty_mic" (or "plughw:X,Y"), mode "local"\|"button", wakeWords, wakeOff, hiddenWakeWords, wakeWord, wakeSilent, wakeSens ""\|"moderate"\|"very", area, duckDB, muted}`; `muted: true` turns the microphone off, `false` leaves it as it is (on: `POST /api/voice/mute`); `mode`: `local` detects the wake word on the speaker (`wakeWords`: up to 2 installed models from `GET /api/voice/wake-words`, default `hey_jarvis`; `wakeOff`: none, listen only after a button press; `wakeWord`: the single field of older versions, kept for a rollback) and sends sound only after it (`wake` of older versions, the wake word in Home Assistant, is loaded as `local`), `button` listens only after the action `voice` |
| `wifi` | Wi-Fi guard `{enabled, intervalSec, lossPct, rttMs, prefer5GHz, penaltyMins, dryRun}`; `lossPct` applies to failed transmissions and to the router check |
| `syslog` | `{enabled, host, port 514, proto "udp"\|"tcp"}` (RFC 5424, facility local0) |
| `holidays`, `mqtt` | removed; accepted and ignored for one release, so that older speakers can still copy their settings here |
| `timezone` | `{timezone: "America/New_York"}` (any IANA zone, default `UTC`; the time zone database is built in). On the Invoke the system clock follows it too (`/data/localtime`), at once and at every start |
| `setup` | `{done: true}`: the setup card is finished or skipped |
| `update` | `{url, channel, auto, autoWindow}`: `url` release page (https, or a mirror under `file:///data/afterparty/updates/`; empty = default), `channel` `""`/`stable` or `beta`, `auto` installs updates in the night window `autoWindow` (`"02:00-05:00"` when empty, local time). Session only. |
| `device` | `{name, dhcpHostname, sendspinServer, bluetoothPairing, startSound?, webPassword?, currentPassword?}`. `webPassword` needs `currentPassword`. Fields left out stay unchanged; an empty `sendspinServer` means find Music Assistant automatically. `startSound` (only where the target has a vendor start sound): `chime`, `original`, `off` or `own` (the one uploaded under Sounds); `GET /api/settings` reports it in `device.startSound`, with `device.startSoundOwn` when an own one is uploaded. Session only. |
| `https` | `{mode ""\|"on"\|"acme", port 443, domain, email, dns "cloudflare"\|"hetzner"\|"desec"\|"netcup"\|"gandi"\|"porkbun"\|"namecheap"\|"acmedns", alias (CNAME target for the challenge, optional), staging, token?, netcupCustomer, netcupPassword?, user (Namecheap, ACME-DNS), server and subdomain (ACME-DNS), secret? (Porkbun)}`. `GET /api/settings` returns it as `https` (secrets only as `tokenSet`, `netcupPasswordSet`, `secretSet`) together with `dnsProviders` (a list of `{id, name, fields: [{id, secret}]}`: the providers and the extra fields each one requires). Saving restarts the web interface. Session only. |

Further helpers for the settings:

- `GET /api/briefing/geocode?q=Hamburg&lang=de`: `[{name, admin, country, countryCode, lat, lon}]` (Open-Meteo; the web interface suggests °F for a place in a country that uses it)
- `POST /api/briefing/check-calendar {url, days}`: fetches a calendar and reports `{total, day, next[]}` (events in the file, on that day, the first titles)
- `GET /api/audio/inputs`: capture devices `[{id, name, card, device, recommended}]`; first `afterparty_mic` (the target's microphone in the audio chain), then the cards raw (no loopback)
- `GET /api/audio/level?dev=afterparty_mic`: microphone level `{rms, peak}` in dBFS (while the voice assistant captures, its own level). Session only; refused while the microphone is muted. `dev` must be one of `GET /api/audio/inputs`, `default` or a plain card number (`hw:`, `plughw:` or `dsnoop:` with card and optional device, e.g. `plughw:2,0`); the same applies to `voice.mic`.
- `GET /api/ha/options`: from Home Assistant (address and admin token under `homeAssistant`): `{tts[], areas[], sensors[{id, name, unit}]}`
- `POST /api/ha/test {url, token}` (empty = stored; the stored token only goes to the stored address; session only): `{ok, version, admin, tts, message, messageEn}`
- `GET /api/discover?kind=sendspin|ha`: searches the Wi-Fi for 3 s (mDNS) and returns `[{name, host, port, url?}]`
- `POST /api/eq/preview`: plays a quiet 6 s sample (bass, chord, treble) through the sound and room correction
- `GET /api/radio/search?country=DE` without `q`: the most popular stations of that country
- `POST /api/services/group {group, enabled}`: switch a service group (Spotify, AirPlay …) on or off
- `POST /api/services/restart {name}`: restart a service
- `GET /api/wifi/scan`: the access points of the own network `[{bssid, freq, rssi, current, avoidedMins}]` (session only);
  `POST /api/wifi/roam {bssid}`: switch to one of them
- `GET /api/led/test`: plays the light ring's `success` animation

## Sounds

- `GET /api/sounds` (`?rescan=1` searches again): returns `{tones, vendor}`.
  - `tones`: Afterparty's own tones `alarm timer chime bell beep wake` (`wake`: after the wake word), each `{id, replaced, seconds}`.
  - `vendor`: the WAV files of the vendor software found on the speaker (start, error …), each
    `{path, name, format {rate, channels, bits}, seconds, replaced, mounted, role}`.
    `role`: when the speaker plays it (`start bt_pairing bt_connected bt_cancelled`); missing: not known to be played.
- `POST /api/sounds/wake {on}`: sound after the wake word on or off (`voice.wakeSilent`).
- `POST /api/sounds/upload?target=tone:<id>|vendor:<path>`: the body is the audio file (WAV, MP3, OGG, FLAC; at most
  12 MB). It is converted to the format of the original and is at most 30 s for vendor sounds, 60 s for tones (2 s for `wake`). Vendor
  sounds are bind-mounted over the original at once and after every boot. Only paths from the list are accepted.
- `POST /api/sounds/reset {target}`: back to the original.
- `POST /api/sounds/play {target, original}`: play on the speaker (like an announcement).
- `GET /api/sounds/file?target=…[&original=1]`: the file as `audio/wav`.

## Logs

- `GET /api/logs?name=<service>`: the last 200 lines. Session only, like the two below.
- `GET /api/logs/names`: the known logs.
- `GET /api/logs/stream?service=<name>` (empty = all): Server-Sent Events `line` with `{time, service, text}`. It
  first sends the last 200 lines, then live lines.

## Access management (session only)

| Request | |
|---|---|
| `GET /api/tokens` | `[{id, name, scope, created, lastUsed}]` |
| `POST /api/tokens {name, scope "read"\|"full"}` | `{token, info}`: the key is shown only now |
| `POST /api/tokens/delete {id}` | |
| `GET /api/ssh-keys` | `[{type, comment, fingerprint, options}]` |
| `POST /api/confirm {password}` | checks the current web password |
| `POST /api/ssh {on, password?}` | SSH on or off; on needs the current web password |
| `POST /api/ssh-keys {key, password}` | adds one key (ed25519, ECDSA or RSA ≥ 2048 bit) with the current web password; active within 30 s |
| `POST /api/ssh-keys/delete {fingerprint}` | the last key cannot be deleted |
| `GET /api/peers` | `{peers [{name, url, online, version, volume, muted, playing, tempC, error, errorEn}], found [{name, url, version, id, known}]}` (found via mDNS `_afterparty._tcp`) |
| `POST /api/peers/add {name, url, token}` | another speaker with one of its keys (scope `full`); with https the certificate fingerprint is pinned |
| `POST /api/peers/delete {url}` | |
| `POST /api/peers/copy {url, sections [...]}` | copy settings sections to the other speaker (`copySections` in `/api/settings`) |
| `POST /api/peers/update {url}` | starts the update there (needs a release key on that speaker) |
| `POST /api/peers/action {url, action}` | run an action there |

## Backup, update

- `GET /api/backup`: download the backup, tar.gz with secrets. Session only.
- `GET /api/diag`: diagnostics package without secrets. Session only.
- `POST /api/restore`: upload a backup (tar.gz body), with the current web password percent-encoded in the header
  `X-Confirm-Password`. Session only.
- `GET /api/update`: check for a new version.
- `POST /api/update/install`: install it.
- `POST /api/update/upload`: multipart `file` + `sig`.
- `POST /api/update/rollback`: back to the previous version.
- `POST /api/system/erase {"password"}`: erase all settings (README, "Erase all settings"). Session only, and the
  current web password again (wrong passwords count like failed sign-ins). The speaker then restarts in setup mode.
  `400` while an update runs or an erase is already under way.
- `POST /api/system/erase-result`: the web interface noted the result of the last erase; status field `erase`
  (`{"result": "incomplete" | "wifi-kept", "reason"}`) is empty from then on. Session only.
- `GET /api/first-password` → `{"open"}`, `POST /api/first-password {"password"}`: after an erase there is no web
  password; the sign-in page sets the new one once and gets a session. Only under an IP address or the
  speaker's own name (`Host`: its host name, `.local`, `.lan`, `localhost`, `ACME_DOMAIN`), not over the setup
  access point, without a key; `409` once a password is set. The first try answers `428`: then someone presses a button on
  the speaker (not the volume dial or reset) within a minute, and the same request again succeeds.
  If a second device asks meanwhile, a press counts for neither (`403`).

Packages are per target; the only one is `afterparty-<version>-invoke.tar.gz`, which the update check picks.

## Local bus

Not part of the web API: the device-internal interface between afterpartyd and its own helper programs (btagent,
castrecv; Go client `src/lfbus`). HTTP on the Unix socket `$AFTERPARTY_RUN/afterparty-bus.sock` (`/run` on the Invoke), mode 600, no authentication beyond file permissions.

| Request | Body / answer |
|---|---|
| `GET /events` | Server-Sent Events. First `volume` with the current state, then: `volume {volume, muted, known}`, `claim {source}` (a source starts; others pause), `bt-pairing {action: open\|close\|toggle}`, `bt-control {action: play\|pause\|stop\|next\|previous}`, `button {name, value}` (devices with buttons). A comment line every 25 s. |
| `GET /state` | `{volume, muted, known}` |
| `POST /volume` | `{volume}` or `{delta}` or `{muted}` |
| `POST /source` | `{name, state, title, artist, album}`: state of a source (now playing, source rule) |
| `POST /ring` | `{animation, repeat}`: `bt_open`, `bt_closed` (ring off), `bt_cancelled` (ring off and the cancel sound), `alarm`, `timer`, `success`; no effect without a ring |
| `POST /bt` | btagent reports `{devices[{addr, name, paired, connected, rssi}], scanning, busy, error, errorEn}` (speakers it sees) and gets `{ok, want}` back: the speaker that should be connected (output `bt:…`), `""` = none |

Event `bt-sink {action: scan\|stop\|connect\|disconnect\|forget, addr}`: commands from the web interface to btagent.

```sh
curl --unix-socket /run/afterparty-bus.sock http://bus/state
curl --unix-socket /run/afterparty-bus.sock -N http://bus/events
```

## Discovery (mDNS)

- **`_afterparty._tcp`:** the web interface. TXT `name`, `version`, `id` (Wi-Fi MAC without colons), `scheme`.
- **`_esphomelib._tcp`:** the ESPHome native API (port 6053). Instance and host name `afterparty-<last 6 hex digits of the
  Wi-Fi MAC>`; TXT `friendly_name`, `version`, `mac`, `platform`, `board`, `network`, and `api_encryption` once it is added
  to Home Assistant; before that `api_encryption_supported` and `api_provisioning=zero-psk` (no secrets).
