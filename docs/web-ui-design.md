# Web UI design

The web interface of afterpartyd (`src/afterpartyd/web/`) has its own small design system. It replaces the
original project's vendored design kit (227 KB of CSS, 27 KB of JS, 1.3 MB of fonts), which the speaker carried in its
flash for every page.

## Idea

The picture is a beacon: a warm light over dark water. The speaker itself has a ring of twelve LEDs. The interface
uses both: a calm night-blue surface, one warm brass light for what matters, and the ring as the one memorable element.
The home page shows the volume as the speaker's own light ring. Everything else stays quiet: plain cards, thin lines,
sentence-case labels and system type.

## Tokens (`app.css`, `:root`)

| Role | Dark (default) | Light | Use |
|---|---|---|---|
| `--bg` | `#0E141D` night | `#EEF1F5` | page |
| `--surface` | `#151D29` | `#FFFFFF` | cards, bars |
| `--raised` | `#1C2634` | `#F5F7FA` | inputs, hover, selected nav |
| `--line` / `--line-2` | `#263244` / `#35435A` | `#DCE2EA` / `#C3CCD8` | borders |
| `--text` / `--text-2` / `--text-3` | `#E8EDF3` / `#AEB9C7` / `#8C99AB` | `#111925` / `#445064` / `#56637A` | text, help, meta |
| `--accent` | `#E8B562` brass | `#E3A63A` | primary buttons, active marker, ring |
| `--accent-text` | `#F0C47C` | `#7C5206` | accent as text on a surface |
| `--ok` `--warn` `--bad` | `#5CCB9F` `#F0A05A` `#F47E80` | `#167A52` `#A0530E` `#BE3236` | status, always with text |

All text pairs meet WCAG AA (4.5:1) on `--surface` and `--bg`; `--text-3` is the lowest (5.3:1 dark, 5.4:1 light).
The theme follows `prefers-color-scheme`; dark is the default.

- **Type:** the system UI face (`system-ui`, SF Pro, Segoe UI Variable, Roboto, Cantarell). No web fonts: the
  phone's own face is already the best-hinted one, and it costs no bytes. Scale (rem at 16 px):
  `.78 / .86 / .94 (body) / 1.06 / 1.3 / 1.75`, plus a 3.2 rem figure in the ring. Weights 400, 560 and 650; figures
  are tabular. Monospace only for logs, keys and addresses.
- **Space:** `--s1..--s7` = 4, 8, 12, 16, 24, 32, 48 px.
- **Radius by rank:** 8 px controls, 14 px cards, 24 px the hero, 999 px pills and switches.
- **Depth:** dark: lines and a 1 px top highlight, no drop shadows. Light: one soft shadow under cards.
- **Motion:** 150 ms colour and transform on controls only; dialogs fade in. Nothing loops. Under
  `prefers-reduced-motion` all transitions are off.

## Components

`app.css` keeps the class names the pages already use, so page logic did not change:

- `.card` (with `h3` title), `.grid` (masonry columns, laid out by `layoutGrids` in `app.js`).
- Buttons: `.btn` + `.btn-accent` (primary), `.btn-outline` (secondary), `.btn-quiet` (text), `.btn-danger`;
  `.btn-sm` is the same 44 px touch height on touch screens. `.is-busy` shows a spinner-free dimmed state.
- Inputs: `.field` > `label` + `.input` / `.select` / `textarea.input`; `.range` sliders with `output` (the filled part of the
  track is `--p`: written into the markup with `rangeFill()`, updated on `input`; Firefox uses `::-moz-range-progress`);
  `.switch` (role=switch), `.seg` (segmented choice, aria-pressed), `.chip` (aria-pressed), `.ring-pick`.
- Status: `.pill[data-state=applied|pending|off|warn|bad]`, `.status[data-state=ok|bad|off]`, `.callout`,
  `.callout-warn`, `.progress-bar`, `.bar`.
- Disclosure: `details.more` (advanced settings, long step-by-step explanations).
- Help: `info()` / `hp()` / `head()` / `lab()` in `core.js` put a `?` button (`.info`, 22 px, 44 px hit area) next to a
  title or label; it opens its text as a native `popover` (`.pop`, centred, at most 20rem wide). Tap, click, Enter,
  Esc and tapping outside, and "only one open at a time", come from the browser; the button carries `popovertarget`,
  `aria-controls`, `aria-describedby` and an `aria-label`. No JavaScript fallback: without `popover` the CSS hides the
  button and shows the text in small print under it. Visible text is a short label, plus one `hint()` line only where it
  prevents a mistake. Cost: about 2.0 KB raw / 1.2 KB gzip (the old `details.help` glossary was 1.5 KB / 0.8 KB).
- Feedback: `.toast[data-kind=ok|error]` (aria-live), the save bar `#savebar`, the confirm dialog `#ask`.
- New on the home page: `.beacon` (light-ring volume dial), `.health` (connection tiles), `.np` (now playing).

## Navigation

Six sections instead of 15 pages (plus the setup page). A section shows its parts one below the other; a row of links
at its top jumps to a part (`#/<section>/<part>`). Sidebar from 900 px; on a phone a bottom bar (Home, Listen,
Speaker, Menu) whose Menu opens all sections as a sheet. `SECTIONS` in `core.js` lists them; each part is a page
object in `PAGES` (`view`, `bind`, `tick`, `leave`) and redraws on its own (`render(part)`), so input in the other
parts stays.

| Section (route) | Parts (anchor) |
|---|---|
| Home (`#/`) | status tiles, now playing and volume, timers and alarms; a "Problems" tile when a service keeps failing |
| Listen (`listen`) | Radio (`radio`, with announcements), Alarms & timers (`alarms`), Briefing (`briefing`) |
| Speaker (`speaker`) | Sound, Sounds, Light ring (if the device has one), Buttons (if it has buttons), Output & Bluetooth (`output`) |
| Home Assistant (`ha`) | connection mode, voice assistant, wake words, address and token, Wyoming, MQTT, API keys |
| Network (`network`) | Wi-Fi & network (`wifi`), Speakers (`speakers`) |
| System (`system`) | Services (`services`), Backup & update (`maint`), Access & logs (`access`) |

Old addresses (`#/alarms`, `#/settings/sound`, `#/devices`, `#/system` …) are replaced by the new one for the same
part (`OLD_ROUTES`, `resolveRoute()`), so bookmarks and links in help texts keep working.

The Home Assistant section follows the connection mode the daemon reports (`settings.homeAssistant.link`). With
ESPHome a short "Managed in Home Assistant" card is shown, and what does not apply there moves into one "Other ways to
connect" disclosure: API keys, MQTT, and the Wyoming card with the port, the listening mode and the wake-word slots
(the speaker always detects the wake word itself and Home Assistant picks it, `voice.go` `settings()`). Microphone,
mute, area (sent as suggested area), ducking, the allowed address (the ESPHome API accepts only that address) and
"Listen now" stay visible, as does "Home Assistant for the speaker" (the briefing uses it in every mode). Nothing is
removed, and the mode can be switched back on the same page. ESPHome selected but its API not running (no allowed
address, port taken) shows as a warning with the daemon's reason. With the Afterparty integration or no Home Assistant everything is shown inline. Entity and area lists
are fetched only when an address and a token are stored (`tokenSet`; the token itself is never sent).

First run: while `setupDone` is false, or the web password is the default and neither Home Assistant nor Music
Assistant is connected, Home starts with a short setup card: password, how to connect (ESPHome, integration, none),
name and room. It only uses existing endpoints and saves the password last (that signs out every browser). "Not now"
hides it (stored on the speaker and in the browser); System > Backup & update opens it again (`#/setup`).

A browser without what the page needs (CSS variables, `fetch`, `ResizeObserver`, `replaceChildren`, `<dialog>`)
gets a calm notice at the top (`boot.js`, `lfMissing()`).

On a phone the bottom bar is fixed. The page keeps room below its last content for the bar (`--bnav`), the device's
safe-area inset and, while the save bar is shown, the save bar (`--savebar`), so nothing is covered when scrolled to
the end.

## Languages

Every text is `T(en, de)` (both, CSS shows one) or `tt(en, de)` (plain text). Texts from the daemon come as `x` (German)
and `xEn` (English): `say(o, 'x')` for plain text, `sayT(o, 'x')` for markup. Service titles come from the service
scripts (`# title:` and `# title-en:`). Durations and other behaviour come from the daemon's status, not the text
(for example the Bluetooth pairing window, `bluetooth.window`). `tests/webui_lang_test.js` draws every page in English
against the demo daemon and fails on German-only text or a missing translation.

Tests against the demo daemon: `webui_inventory_test.js` checks that every control id of the old UI
(`tests/webui_inventory.json`, `--record` to rewrite) is still there in each connection mode, and that every help
text (by its English and German text) is still shown; `webui_sections_test.js` checks the old-route redirects, the
mode-aware hiding, the popover wiring and the old-browser notice. `tests/browsers/run.sh` loads Home and every
section in WebKit (iPhone 13, iPhone SE), Chromium (Pixel 7), Firefox (390 px) and at 320 px: no console errors, no
sideways scrolling, popovers open and close, the bottom bar works. It is skipped without Python Playwright.

## Changes and why

| Change | Why |
|---|---|
| Home page: the volume as a ring of 12 lights, now playing beside it, one row of connection tiles (Home Assistant, Music Assistant/Sendspin, Wi-Fi, version and update, wake words, Bluetooth), then timers and alarms (announcements moved to Listen, services to System) | The old overview was six numbers and seven equal cards; the questions "what's playing, is everything connected, am I up to date" took scrolling. |
| Grouped navigation instead of 10 tabs + 6 settings chips | Two levels of tabs were hard to scan and scrolled sideways on a phone; settings and connections are now found by what they are about. |
| Six sections with parts instead of 15 pages; old routes redirect | Fewer places to look; related settings (all of Home Assistant, all of the speaker) on one page. |
| Explanations behind `?` popovers instead of paragraphs and "Learn more" | Cards show what to set, not how it works; the text is one tap away and still all there. |
| Home Assistant section follows the connection mode | With ESPHome, Wyoming, MQTT and API keys do nothing; folding them away leaves what matters. |
| First-run card on Home instead of a separate setup page | Asks only what is needed before anything else (password, connection, name and room); the rest has sensible defaults. |
| Confirm dialog (`ask()`) replaces `window.confirm` | Native dialogs can be suppressed by the browser (then the action silently does nothing), cannot name the action on the button, and look foreign. The dialog names the action ("Delete", "Install") and marks destructive ones. |
| Advanced and rarely needed parts folded (`details.more`): per-source volume limits, the long Home Assistant explanations, adding wake-word models, MQTT TLS options, monitoring/syslog | The everyday settings fit on one screen; the rest is one click away and never hidden behind a mode. |
| Section labels in sentence case, no monospace caps | Easier to read, calmer, and the same in both languages. |
| The vendored design kit, its fonts and its script removed; a 2 KB `boot.js` sets the language before first paint (the stored choice, else German for a German browser, else English) | Web folder 1.81 MB → 0.28 MB in the binary's flash, 685 KB → 99 KB gzip to download on a phone. |
| Pre-login allow-list: the design kit's paths removed, `/boot.js` added | Fewer unauthenticated paths. |

## Size budget

The assets are embedded uncompressed in the binary (`go:embed`), so raw bytes cost flash; gzip bytes cost the phone.
Budget: the web folder must not grow. Measure with:

```sh
cd src/afterpartyd/web && find . -type f -exec cat {} + | wc -c && find . -type f -exec gzip -9c {} \; | wc -c
```

## Developing

`demo/start.sh [en|de]` builds the demo daemon (build tag `demo`, no device needed) and serves the UI with made-up data
on http://127.0.0.1:8099/. Check every page at 390 px and 1440 px wide, in both colour schemes, and with the keyboard.
