'use strict';
// Weboberfläche von afterpartyd. Gestaltung: app.css (Bausteine und Farben, docs/web-ui-design.md).
// Alle sichtbaren Texte gibt es zweisprachig (lang="en" / lang="de"), den Umschalter setzt boot.js.

const $ = (s, e = document) => e.querySelector(s);
const $$ = (s, e = document) => [...e.querySelectorAll(s)];
const esc = s => String(s ?? '').replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
const T = (en, de) => `<span lang="en">${en}</span><span lang="de">${de}</span>`;
const tt = (en, de) => (document.documentElement.lang === 'de' ? de : en);
// Text eines Statusfelds in der Sprache der Oberfläche: der Dienst schickt zu Feld "x" die englische Fassung als "xEn"
const say = (o, k) => (o ? tt(o[k + 'En'] || o[k] || '', o[k] || '') : '');
// Schieberegler: gefüllter Teil der Spur über --p (app.css). Beim Zeichnen steht er im Markup (rangeFill), beim Ziehen
// setzt ihn das input-Ereignis (app.js); wer value von Hand setzt, ruft fillRange.
const rangePct = (v, min, max) => Math.max(0, Math.min(100, Math.round((v - min) * 100 / (max - min)))) + '%';
const rangeFill = (v, min, max) => `style="--p:${rangePct(+v || 0, min, max)}"`;
const fillRange = el => el.style.setProperty('--p', rangePct(+el.value, +el.min, +el.max));
// dasselbe als Markup in beiden Sprachen (maskiert): folgt dem Umschalter ohne neues Zeichnen
const sayT = (o, k) => (o ? T(esc(o[k + 'En'] || o[k] || ''), esc(o[k] || '')) : '');

const ICON = {
  play: '<path d="M7 5v14l12-7z"/>', stop: '<rect x="6" y="6" width="12" height="12"/>',
  plus: '<path d="M12 5v14M5 12h14"/>', trash: '<path d="M5 7h14M10 7V4h4v3M7 7l1 13h8l1-13"/>',
  bt: '<path d="M7 7l10 10-5 4V3l5 4L7 17"/>', save: '<path d="M5 4h11l3 3v13H5zM8 4v5h7V4M8 20v-6h8v6"/>',
  snooze: '<path d="M5 6h6L5 12h6M13 9h5l-5 5h5"/>', test: '<circle cx="12" cy="12" r="3"/><path d="M12 3v3M12 18v3M3 12h3M18 12h3"/>',
  restart: '<path d="M4 12a8 8 0 1 0 3-6.2M4 4v5h5"/>', pause: '<path d="M8 5v14M16 5v14"/>', next: '<path d="M6 5l9 7-9 7zM18 5v14"/>',
  bell: '<path d="M6 16V11a6 6 0 0 1 12 0v5l2 2H4zM10 20a2 2 0 0 0 4 0"/>', down: '<path d="M12 4v12M7 11l5 5 5-5M5 20h14"/>', up: '<path d="M12 20V8M7 13l5-5 5 5M5 4h14"/>', skip: '<path d="M5 5l14 14M12 3a9 9 0 1 0 0 18"/>',
  sun: '<circle cx="12" cy="13" r="4"/><path d="M12 3v3M4.9 6.9l2.1 2.1M19.1 6.9 17 9M2 13h3M19 13h3M3 19h18"/>', mic: '<rect x="9" y="3" width="6" height="11" rx="3"/><path d="M5 11a7 7 0 0 0 14 0M12 18v3"/>',
  search: '<circle cx="11" cy="11" r="6"/><path d="M20 20l-4.5-4.5"/>', key: '<circle cx="8" cy="15" r="4"/><path d="M11 12l9-9M17 6l3 3M15 8l2 2"/>',
  copy: '<rect x="9" y="9" width="11" height="11"/><path d="M5 15V4h11"/>', arrowUp: '<path d="M12 19V5M6 11l6-6 6 6"/>', arrowDown: '<path d="M12 5v14M6 13l6 6 6-6"/>',
  wave: '<path d="M3 12h3l2-6 4 12 3-9 2 3h4"/>',
  home: '<path d="M4 11l8-7 8 7v9H4z"/>', radio: '<circle cx="12" cy="12" r="3"/><path d="M5 5a10 10 0 0 0 0 14M19 5a10 10 0 0 1 0 14"/>', menu: '<path d="M4 7h16M4 12h16M4 17h16"/>',
  speaker: '<rect x="6" y="3" width="12" height="18" rx="3"/><circle cx="12" cy="14" r="3"/><path d="M12 7h.01"/>',
  ring: '<circle cx="12" cy="12" r="8" stroke-dasharray="2.2 2"/><circle cx="12" cy="12" r="2.5"/>',
  buttons: '<circle cx="12" cy="12" r="8"/><path d="M12 8v4M9 15h6"/>',
  ha: '<path d="M4 11l8-7 8 7v9H4z"/><circle cx="12" cy="13" r="1.6"/><path d="M12 14.6V20M9 17l3-2 3 2"/>',
  wifi: '<path d="M3 9a14 14 0 0 1 18 0M6 12.5a9 9 0 0 1 12 0M9 16a4 4 0 0 1 6 0"/><circle cx="12" cy="19" r=".8"/>',
  update: '<path d="M12 3v11M7 9l5 5 5-5"/><path d="M4 16v4h16v-4"/>',
  shield: '<path d="M12 3l8 3v6c0 4.5-3.4 8-8 9-4.6-1-8-4.5-8-9V6z"/><path d="M9 12l2 2 4-4"/>',
  vol: '<path d="M4 9h4l5-4v14l-5-4H4z"/><path d="M16.5 8.5a5 5 0 0 1 0 7M19 6a8.5 8.5 0 0 1 0 12"/>', mute: '<path d="M4 9h4l5-4v14l-5-4H4z"/><path d="M17 9.5l5 5M22 9.5l-5 5"/>',
  music: '<path d="M9 18V6l10-2v12"/><circle cx="7" cy="18" r="2"/><circle cx="17" cy="16" r="2"/>',
};
const ico = n => `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${ICON[n] || ''}</svg>`;

// Teile: pages/ trägt sie ein. view() HTML, bind() Bedienung, tick() je Status, leave(nächster Bereich)
const PAGES = {};

// Bereiche: [Route, Symbol, en, de, Teile]; Teil: [Anker, PAGES-Name, en, de, Fähigkeit]
const SECTIONS = [
  ['', 'home', 'Home', 'Start', [['', 'overview', 'Home', 'Start']]],
  ['listen', 'radio', 'Listen', 'Hören', [['radio', 'radio', 'Radio', 'Radio'], ['alarms', 'alarms', 'Alarms & timers', 'Wecker & Timer'], ['briefing', 'briefing', 'Briefing', 'Briefing']]],
  ['speaker', 'speaker', 'Speaker', 'Lautsprecher', [['sound', 'sound', 'Sound', 'Klang'], ['sounds', 'sounds', 'Sounds', 'Klänge'], ['ring', 'ring', 'Light ring', 'Leuchtring', 'ring'],
    ['buttons', 'buttons', 'Buttons', 'Tasten', 'buttons'], ['output', 'output', 'Output & Bluetooth', 'Ausgabe & Bluetooth']]],
  ['ha', 'ha', 'Home Assistant', 'Home Assistant', [['', 'ha', 'Home Assistant', 'Home Assistant']]],
  ['network', 'wifi', 'Network', 'Netzwerk', [['wifi', 'network', 'Wi-Fi & network', 'WLAN & Netzwerk'], ['speakers', 'devices', 'Speakers', 'Lautsprecher']]],
  ['system', 'shield', 'System', 'System', [['services', 'services', 'Services', 'Dienste'], ['maint', 'maint', 'Backup & update', 'Sicherung & Update'], ['access', 'system', 'Access & logs', 'Zugang & Protokolle']]],
];
// wozu ein Teil da ist (Hinweis an der Überschrift)
const PART_INFO = {
  overview: ['What is playing and whether everything is connected.', 'Was gerade läuft und ob alles verbunden ist.'],
  radio: ['Your stations, and a search to find new ones.', 'Deine Sender und eine Suche nach neuen.'],
  alarms: ['Timers, alarms and the time zone they use.', 'Timer, Wecker und die Zeitzone, nach der sie gehen.'],
  briefing: ['A spoken summary of your day: weather, calendar, news and more.', 'Ein gesprochener Überblick über den Tag: Wetter, Kalender, Nachrichten und mehr.'],
  sound: ['Tone, room correction and how loud each source may play.', 'Klang, Raumkorrektur und wie laut jede Quelle spielen darf.'],
  output: ['The speaker name, Bluetooth pairing and where the sound comes out.', 'Name des Lautsprechers, Bluetooth-Kopplung und wo der Ton herauskommt.'],
  ring: ['What the light ring shows while music plays.', 'Was der Leuchtring zeigt, während Musik läuft.'],
  sounds: ['Alarm tones, chimes and the sounds of the speaker itself.', 'Wecktöne, Gongs und die Klänge des Lautsprechers selbst.'],
  buttons: ['What each button on the speaker does.', 'Was jede Taste am Lautsprecher tut.'],
  ha: ['Home Assistant, the voice assistant and wake words.', 'Home Assistant, Sprachassistent und Aktivierungswörter.'],
  network: ['Wi-Fi quality, the Wi-Fi guard and how the speaker is found.', 'WLAN-Qualität, der WLAN-Wächter und wie der Lautsprecher gefunden wird.'],
  devices: ['Other Afterparty speakers: status, updates and copying settings.', 'Weitere Afterparty-Lautsprecher: Zustand, Updates und Einstellungen kopieren.'],
  services: ['Switch receivers on or off, restart them and read their logs.', 'Empfänger ein- und ausschalten, neu starten und ihre Protokolle lesen.'],
  maint: ['Updates, backups and a diagnostics package for bug reports.', 'Updates, Sicherungen und ein Diagnosepaket für Fehlerberichte.'],
  system: ['Keys, password, HTTPS, monitoring and the live log.', 'Schlüssel, Passwort, HTTPS, Überwachung und das Live-Protokoll.'],
};
// alte Lesezeichen
const OLD_ROUTES = {
  radio: 'listen/radio', alarms: 'listen/alarms', briefing: 'listen/briefing', settings: 'speaker/sound', 'settings/sound': 'speaker/sound',
  'settings/output': 'speaker/output', 'settings/ring': 'speaker/ring', 'settings/sounds': 'speaker/sounds', buttons: 'speaker/buttons',
  network: 'network/wifi', devices: 'network/speakers', 'settings/services': 'system/services', 'settings/maint': 'system/maint', system: 'system/access', setup: '',
};
// resolveRoute('#/alarms') -> { sec: 'listen', slug: 'alarms', to: 'listen/alarms' }
function resolveRoute(h) {
  h = String(h || '').replace(/^#?\/?/, '').replace(/\/$/, '');
  let to = OLD_ROUTES[h];
  if (to === undefined && h.startsWith('settings/')) to = 'speaker/sound';
  const [sec, slug = ''] = (to ?? h).split('/');
  const s = SECTIONS.find(x => x[0] === sec);
  if (!s) return { sec: '', slug: '', to: '', setup: false };
  return { sec, slug: s[4].some(p => p[0] === slug) ? slug : '', to, setup: h === 'setup' };
}
const sectionOf = sec => SECTIONS.find(x => x[0] === sec) || SECTIONS[0];
const partsOf = sec => sectionOf(sec)[4].filter(p => !p[4] || can(p[4]));

let S = null;        // Status
// Fähigkeiten des Zielgeräts (Status device.capabilities: buttons, ring, vendorSounds, vendorVolume). Ohne Angabe
// (ältere Version) gilt alles als vorhanden.
const can = c => !S || !S.device || (S.device.capabilities || []).includes(c);
let CFG = null;      // Einstellungen
let route = null;     // offener Bereich ('' = Start)
const shown = page => route !== null && partsOf(route).some(p => p[1] === page);
let draft = {};      // ungespeicherte Änderungen je Ansicht
let dragging = false;
let dirty = false;   // ungespeicherte Eingaben in der aktuellen Ansicht: dann nichts von außen überschreiben
let cfgSig = '';

// api(pfad, methode, inhalt, frist, roh): Frist (ms) für Abfragen im Hintergrund, sonst hängen sie im Netzausfall
// minutenlang und belegen die wenigen Verbindungen des Browsers. roh: Datei (ihr Content-Type) oder FormData (true)
async function api(path, method = 'GET', body, waitMs, raw, extra) {
  const ctl = waitMs ? new AbortController() : null;
  const t = ctl && setTimeout(() => ctl.abort(), waitMs);
  try {
    const r = await fetch(path, { method, headers: raw === true ? undefined : { 'Content-Type': raw || 'application/json', ...extra }, body: raw || body === undefined ? body : JSON.stringify(body), signal: ctl ? ctl.signal : undefined });
    const j = await r.json().catch(() => ({}));
    if (sessionGone(r, j) && path !== '/api/login') { throw signedOut(); }
    if (!r.ok) throw new Error(tt(j.errorEn || j.error, j.error) || r.statusText);
    return j;
  } finally { clearTimeout(t); }
}
// Sitzung abgelaufen: das sagt nur der Lautsprecher selbst (401 mit {"error":"login"}). Ein 401 von anderswo (Proxy,
// WLAN-Portal während eines Ausfalls) beendet nichts.
const sessionGone = (r, j) => r.status === 401 && j.error === 'login';
// Zur Anmeldung neu laden, außer bei Ungespeichertem: dann sagt der Fehler (signedOut), was zu tun ist.
function signedOut() {
  if (!editing()) location.reload();
  const e = new Error(tt('Signed out: your changes are not saved. Sign in again in another tab, then save here.',
    'Abgemeldet: Deine Änderungen sind nicht gespeichert. In einem anderen Tab neu anmelden, dann hier speichern.'));
  e.signedOut = true;
  return e;
}
// toast(text, art, {label, fn}): mit Aktion (z. B. Rückgängig) bleibt er länger stehen
function toast(msg, kind, action) {
  const d = document.createElement('div');
  d.className = 'toast';
  if (kind) d.dataset.kind = kind;
  const t = document.createElement('span'); t.textContent = msg; d.appendChild(t);
  if (action) {
    const b = document.createElement('button');
    b.type = 'button'; b.className = 'toast-action'; b.textContent = action.label;
    b.onclick = () => { d.remove(); action.fn(); };
    d.appendChild(b);
  }
  if (kind === 'error') d.setAttribute('role', 'alert');
  $('#toasts').appendChild(d);
  // stays while the pointer or the focus is on it, so that its button can be reached
  let t0 = null;
  const leave = () => { clearTimeout(t0); t0 = setTimeout(() => d.remove(), action ? 9000 : 4500); }, stay = () => clearTimeout(t0);
  d.onmouseenter = stay; d.onmouseleave = leave;
  d.addEventListener('focusin', stay); d.addEventListener('focusout', leave);
  leave();
  return d;
}
// Undo of a removed entry works on the draft; once that is saved or thrown away the button would do nothing.
// id: only entries of this card (and those without one)
const dropUndo = id => $$('#toasts [data-undo]').forEach(d => { if (!id || !d.dataset.undo || d.dataset.undo === id) d.remove(); });
// ask(frage, knopf, gefährlich): Bestätigung im eigenen Dialog (#ask); der Knopf nennt die Aktion. Ohne <dialog>
// (alte Browser, Tests) die Rückfrage des Browsers.
function ask(msg, yes, danger) {
  const d = $('#ask');
  if (!d || typeof d.showModal !== 'function') return Promise.resolve(confirm(msg));
  $('#ask-msg').textContent = msg;
  const y = $('#ask-yes'), n = $('#ask-no');
  y.textContent = yes || tt('OK', 'OK'); y.className = 'btn ' + (danger ? 'btn-danger' : 'btn-accent');
  n.textContent = tt('Cancel', 'Abbrechen');
  return new Promise(res => {
    const done = v => { d.onclose = null; if (d.open) d.close(); res(v); };
    y.onclick = () => done(true); n.onclick = () => done(false);
    d.onclose = () => res(false); // Esc
    d.showModal(); (danger ? n : y).focus();
  });
}
// askPw: wie ask, mit dem aktuellen Web-Passwort (Zugang ändern); '' = abgebrochen
async function askPw(msg, yes, danger) {
  const p = $('#ask-pw');
  if (!p || typeof $('#ask').showModal !== 'function') return prompt(msg) || '';
  p.value = ''; p.classList.remove('hidden');
  p.onkeydown = e => { if (e.key === 'Enter') { e.preventDefault(); $('#ask-yes').click(); } };
  const answer = ask(`${msg} ${tt('Enter the current web password.', 'Dafür das aktuelle Web-Passwort eingeben.')}`, yes, danger); p.focus();
  const ok = await answer, v = p.value;
  p.value = ''; p.classList.add('hidden');
  return ok ? v : '';
}
// Fehlermeldungen mit Lösungsweg: bekannte Ursachen erklären, die Originalmeldung bleibt in Klammern
const ERRHINTS = [
  [/\b401\b|unauthori[sz]ed/i, ['The key or token was refused: check it (Home Assistant: profile > security > long-lived access token).', 'Schlüssel oder Token wurde abgelehnt: bitte prüfen (Home Assistant: Profil > Sicherheit > langlebiges Zugriffstoken).']],
  [/\b403\b|forbidden/i, ['Not allowed: templates and lists need the token of an administrator.', 'Nicht erlaubt: Vorlagen und Auswahllisten brauchen das Token eines Administrators.']],
  [/no such host|server misbehaving|lookup /i, ['Address not found: check the spelling or use the IP address.', 'Adresse nicht gefunden: Schreibweise prüfen oder die IP-Adresse nehmen.']],
  [/connection refused/i, ['Nothing answers there: is the service running and the port right?', 'Dort antwortet nichts: Läuft der Dienst, stimmt der Port?']],
  [/timeout|deadline exceeded/i, ['No answer in time: is the device switched on and in the same network?', 'Keine Antwort: Ist das Gerät an und im selben Netz?']],
  [/certificate|x509/i, ['Certificate problem: for a self-signed certificate use http or allow it where offered.', 'Zertifikatsproblem: bei selbst signiertem Zertifikat http nehmen oder es dort erlauben, wo angeboten.']],
  [/failed to fetch|networkerror|load failed/i, ['The speaker is not reachable from this browser right now.', 'Der Lautsprecher ist von diesem Browser aus gerade nicht erreichbar.']],
  [/device or resource busy/i, ['The microphone is in use (voice assistant). Try again in a moment.', 'Das Mikrofon ist belegt (Sprachassistent). Gleich noch einmal versuchen.']],
];
const friendly = msg => { const h = ERRHINTS.find(([re]) => re.test(msg || '')); return h ? `${tt(...h[1])} (${msg})` : msg; };
async function act(fn, okMsg) {
  try { await fn(); if (okMsg) toast(okMsg, 'ok'); await refresh(); }
  catch (e) { toast(friendly(e.message), 'error'); }
}
// Löschen mit Rückgängig: list.splice(i, 1), Hinweis mit Knopf, der den Eintrag zurücklegt
function removeWithUndo(list, i, what, sid) {
  const [item] = list.splice(i, 1), part = partHint;
  markDirtyIds(sid ? [sid] : currentSavers());
  render(part);
  toast(tt(`${what} removed`, `${what} entfernt`), 'ok', { label: tt('Undo', 'Rückgängig'), fn: () => { list.splice(i, 0, item); render(part); } }).dataset.undo = sid || '';
}
// Ziehen zum Sortieren (.is-picked / .drop-gap): Griff [data-grip] in einem Eintrag [data-di]; die Pfeile bleiben
// für Tastatur und Touch. before() sammelt die Eingaben ein, getList() liefert die Liste, after() zeichnet neu.
function bindDrag(box, before, getList, sid) {
  if (!box) return;
  let from = null;
  $$('[data-grip]', box).forEach(g => {
    const it = g.closest('[data-di]');
    g.onpointerdown = () => it.setAttribute('draggable', 'true');
    it.ondragstart = e => { from = +it.dataset.di; it.classList.add('is-picked'); e.dataTransfer.effectAllowed = 'move'; e.dataTransfer.setData('text/plain', String(from)); };
    it.ondragend = () => { it.removeAttribute('draggable'); it.classList.remove('is-picked'); $$('.drop-gap', box).forEach(x => x.classList.remove('drop-gap')); from = null; };
    it.ondragover = e => { if (from === null) return; e.preventDefault(); $$('.drop-gap', box).forEach(x => x !== it && x.classList.remove('drop-gap')); it.classList.add('drop-gap'); };
    it.ondrop = e => {
      e.preventDefault();
      const to = +it.dataset.di; if (from === null || to === from) return;
      before(); const L = getList(); const [x] = L.splice(from, 1); L.splice(to, 0, x); from = null;
      markDirtyIds([sid]); render();
    };
  });
}
const grip = () => `<span class="grip" data-grip title="${tt('Drag to sort', 'Ziehen zum Sortieren')}" aria-hidden="true"></span> `;
// Schnellwahl unter einem Zahlenfeld: Chips, die den Wert setzen
const presets = (id, vals, unit, cur) => `<div class="chips presets">${vals.map(v => `<button type="button" class="chip is-filter" data-set="${id}" data-v="${v}" aria-pressed="${+cur === v}">${v}${unit}</button>`).join('')}</div>`;
function bindPresets(root = document) {
  $$('[data-set]', root).forEach(b => b.onclick = () => {
    const inp = $('#' + b.dataset.set); inp.value = b.dataset.v; inp.dispatchEvent(new Event('input', { bubbles: true }));
    $$(`[data-set="${b.dataset.set}"]`, root).forEach(x => x.setAttribute('aria-pressed', x === b));
  });
}

// ---------------------------------------------------------------- Bausteine
const STATES = { playing: ['playing', 'spielt'], paused: ['paused', 'pausiert'], stopped: ['stopped', 'gestoppt'], idle: ['idle', 'bereit'], buffering: ['buffering', 'lädt'], reconnecting: ['reconnecting …', 'verbindet neu …'] };
const stateLabel = st => (STATES[st] ? T(...STATES[st]) : esc(st));
const sw = (id, on, en, de) => `<button class="switch" role="switch" id="${id}" aria-checked="${!!on}" type="button"><span class="switch-track"></span><span class="switch-label">${T(en, de)}</span></button>`;
const GLOSS = {
  https: ['Own certificate: encrypted at once, the browser warns on the first visit. Let\'s Encrypt: a trusted certificate for a domain of yours, fetched over the DNS challenge - the speaker does not have to be reachable from the internet.', 'Eigenes Zertifikat: sofort verschlüsselt, der Browser warnt beim ersten Besuch. Let\'s Encrypt: ein vertrauenswürdiges Zertifikat für eine eigene Domain, abgeholt über die DNS-Challenge - der Lautsprecher muss dafür nicht aus dem Internet erreichbar sein.'],
  acmedomain: ['A name in a domain you manage at the DNS provider, e.g. speaker.example.com. In your own network it must point to the speaker (router, Pi-hole or local DNS); a public entry is not needed.', 'Ein Name in einer Domain, die du beim DNS-Anbieter verwaltest, z. B. lautsprecher.example.de. Im eigenen Netz muss er auf den Lautsprecher zeigen (Router, Pi-hole oder eigener DNS); ein öffentlicher Eintrag ist nicht nötig.'],
  acmealias: ['Optional. Keeps the access data on the speaker small: point _acme-challenge of your domain by CNAME to a name in another zone (e.g. a free deSEC zone) and enter that name here. The speaker then only needs a token for that zone, not for your domain - important with netcup, whose API key may change every zone of the account. The DNS provider above is then the one of that zone.', 'Optional. Hält die Zugangsdaten auf dem Lautsprecher klein: _acme-challenge deiner Domain per CNAME auf einen Namen in einer anderen Zone zeigen lassen (z. B. eine kostenlose deSEC-Zone) und diesen Namen hier eintragen. Der Lautsprecher braucht dann nur ein Token für diese Zone, nicht für deine Domain - wichtig bei netcup, dessen API-Schlüssel alle Zonen des Kontos ändern darf. Der DNS-Anbieter oben ist dann der dieser Zone.'],
  staging: ['Let\'s Encrypt test service: browsers do not trust its certificates, but its limits are generous. Use it to check the settings, then switch it off.', 'Testdienst von Let\'s Encrypt: Browser vertrauen seinen Zertifikaten nicht, dafür sind die Grenzen großzügig. Zum Prüfen der Angaben, danach ausschalten.'],
  q: ['Q is the width of a filter: higher = narrower. Room modes need about 3 to 6.', 'Q ist die Breite eines Filters: höher = schmaler. Für Raummoden etwa 3 bis 6.'],
  db: ['Decibel: +6 dB is roughly twice as loud, −6 dB half as loud.', 'Dezibel: +6 dB ist etwa doppelt so laut, −6 dB halb so laut.'],
  duck: ['How much quieter the music gets meanwhile (in dB). 20 dB is clearly quieter, 40 dB almost silent.', 'Wie viel leiser die Musik solange wird (in dB). 20 dB ist deutlich leiser, 40 dB fast stumm.'],
  trim: ['Makes a source that is always too loud quieter, in dB (e.g. Bluetooth from a phone).', 'Macht eine Quelle, die immer zu laut ist, leiser, in dB (z. B. Bluetooth vom Handy).'],
  halink: ['Home Assistant finds the speaker by itself, like its own voice devices, through its built-in ESPHome integration. It sets the encryption key when you add the speaker.', 'Home Assistant findet den Lautsprecher von selbst, wie seine eigenen Sprachgeräte, über die eingebaute ESPHome-Integration. Den Schlüssel setzt es beim Hinzufügen selbst.'],
  dhcp: ['The name the speaker gives the router. Most routers then reach it as name.lan or name.fritz.box.', 'Der Name, den der Lautsprecher dem Router nennt. Die meisten Router erreichen ihn dann als name.lan oder name.fritz.box.'],
  sendspin: ['Sendspin is how Music Assistant streams to speakers. Leave empty to find it automatically; if that fails (router blocks multicast), pick it here.', 'Sendspin ist der Weg, auf dem Music Assistant an Lautsprecher streamt. Leer lassen = automatisch finden; klappt das nicht (Router sperrt Multicast), hier auswählen.'],
  tts: ['Text-to-speech entity in Home Assistant, e.g. tts.piper (local) or tts.home_assistant_cloud.', 'Sprachausgabe-Entität in Home Assistant, z. B. tts.piper (lokal) oder tts.home_assistant_cloud.'],
  token: ['A long-lived access token: in Home Assistant click your profile > Security > Long-lived access tokens > Create. For templates and lists it must belong to an administrator.', 'Ein langlebiges Zugriffstoken: in Home Assistant aufs Profil klicken > Sicherheit > Langlebige Zugriffstoken > Erstellen. Für Vorlagen und Auswahllisten muss es einem Administrator gehören.'],
  template: ['A Home Assistant template: text with {{ states(\'sensor.name\') }} for current values. Pick a sensor to insert it.', 'Eine Home-Assistant-Vorlage: Text mit {{ states(\'sensor.name\') }} für aktuelle Werte. Sensor auswählen, dann wird er eingefügt.'],
  ics: ['The address of a calendar in iCalendar format (.ics or webcal://). Most calendars offer a "secret address" or "subscribe" link.', 'Die Adresse eines Kalenders im iCalendar-Format (.ics oder webcal://). Die meisten Kalender bieten eine „geheime Adresse“ oder einen Abo-Link.'],
  rtt: ['Round trip: how long a packet takes to the router and back. Under 30 ms is good in Wi-Fi.', 'Laufzeit: wie lange ein Paket zum Router und zurück braucht. Unter 30 ms ist im WLAN gut.'],
  loss: ['Share of packets that never arrive. Above a few percent music starts to drop out.', 'Anteil der Pakete, die nie ankommen. Ab wenigen Prozent setzt Musik aus.'],
  loudness: ['Loudness adds bass and treble the quieter the speaker plays, as our hearing loses them at low volume.', 'Loudness hebt Bass und Höhen an, je leiser der Lautsprecher spielt, weil das Gehör sie leise schlechter wahrnimmt.'],
  night: ['Night mode evens out loud and quiet passages (compressor), so dialogue stays understandable without waking anyone.', 'Der Nachtmodus gleicht laute und leise Stellen an (Kompressor), damit Sprache verständlich bleibt, ohne jemanden zu wecken.'],
  devname: ['This is how the speaker shows up in Spotify, AirPlay, Cast, UPnP and Bluetooth.', 'So erscheint der Lautsprecher in Spotify, AirPlay, Cast, UPnP und Bluetooth.'],
  apikey: ['A key for programs (scripts, other speakers, Prometheus): "full" may change settings, "read" only read.', 'Ein Schlüssel für Programme (Skripte, andere Lautsprecher, Prometheus): „voll“ darf Einstellungen ändern, „lesen“ nur lesen.'],
};
// Erklärung hinter „?“ (popover). tt: einsprachig für aria-describedby; Kennung aus dem Text, Wiederholung -2, -3 …
const popSeen = new Map();
const popId = s => { let h = 7; for (let i = 0; i < s.length; i++) h = (h * 31 + s.charCodeAt(i)) | 0; const id = 'pop-' + (h >>> 0).toString(36), n = (popSeen.get(id) || 0) + 1; popSeen.set(id, n); return n > 1 ? id + '-' + n : id; };
// Draws one card again by itself, and only if something changed. Its help texts get the same ids as before: ids that
// count up would make every drawing look like a change.
function redraw(el, view) {
  $$('.pop', el).forEach(x => popSeen.delete(x.id.replace(/-\d+$/, '')));
  return patch(el, view());
}
function info(en, de, about) {
  const id = popId(en);
  return `<button class="info" popovertarget="${id}" aria-controls="${id}" aria-describedby="${id}" aria-label="${esc(about ? tt('About ', 'Zu ') + about : tt('Explain', 'Erklären'))}">?</button><span class="pop" id="${id}" popover>${tt(en, de)}</span>`;
}
// help: GLOSS-Schlüssel oder [en, de]
const hp = (help, about) => { const h = typeof help === 'string' ? GLOSS[help] : help; return h ? info(h[0], h[1], about) : ''; };
const head = (en, de, help) => `<h3>${T(en, de)}${hp(help, tt(en, de))}</h3>`;
const hint = (en, de) => `<p class="hint">${T(en, de)}</p>`;
const lab = (id, en, de, help) => `<div class="lab"><label for="${id}">${T(en, de)}</label>${hp(help, tt(en, de))}</div>`;
const fld = (id, en, de, val, extra = '', help = '') => `<div class="field">${lab(id, en, de, help)}<input class="input" id="${id}" value="${esc(val)}" ${extra}></div>`;
const saveBtn = (id, extra = '') => `<button class="btn btn-accent btn-sm" id="${id}"${extra}>${ico('save')}${T('Save', 'Speichern')}</button>`;
const kpi = (v, en, de) => `<div class="kpi"><b>${v}</b><span>${T(en, de)}</span></div>`;
function seg(id, opts, val) {
  return `<div class="seg" id="${id}" role="group">${opts.map(([v, en, de]) => `<button type="button" data-v="${v}" aria-pressed="${v === val}">${T(en, de)}</button>`).join('')}</div>`;
}
function bindSw(root = document) {
  $$('.switch', root).forEach(b => b.onclick = () => { b.setAttribute('aria-checked', b.getAttribute('aria-checked') !== 'true'); b.dispatchEvent(new Event('change')); });
}
function bindSeg(root = document) {
  $$('.seg', root).forEach(g => $$('button', g).forEach(b => b.onclick = () => {
    $$('button', g).forEach(x => x.setAttribute('aria-pressed', x === b));
    g.dispatchEvent(new Event('change'));
  }));
}
const segVal = id => { const b = $(`#${id} button[aria-pressed="true"]`); return b ? b.dataset.v : ''; };
const swVal = id => $(`#${id}`).getAttribute('aria-checked') === 'true';
const fmtDur = s => { s = Math.max(0, Math.round(s)); const h = Math.floor(s / 3600), m = Math.floor(s % 3600 / 60), x = s % 60; return (h ? h + ':' + String(m).padStart(2, '0') : m) + ':' + String(x).padStart(2, '0'); };
const fmtUp = s => { const d = Math.floor(s / 86400), h = Math.floor(s % 86400 / 3600), m = Math.floor(s % 3600 / 60); return d ? `${d}d ${h}h` : h ? `${h}h ${m}m` : `${m}m`; };
const band = f => (f > 4000 ? '5 GHz' : f ? '2.4 GHz' : '–');
const fmtTime = iso => iso ? new Date(iso).toLocaleString([], { weekday: 'short', hour: '2-digit', minute: '2-digit' }) : '–';

// ---------------------------------------------------------------- Speichern-Leiste
// Eine Leiste sammelt alle ungespeicherten Änderungen. Karten melden sich mit saver(id, fn) an; Bereich ist die Karte
// des Knopfs oder data-scope. Geändertes steht in dirtySavers, bis gespeichert oder verworfen ist.
let SAVERS = [];
const dirtySavers = new Set();
// Frist je Speicherung: im WLAN-Ausfall käme sonst nie eine Meldung; erneutes Speichern schadet nicht.
const SAVE_WAIT_MS = 20000;
function inTime(p) {
  let t;
  const late = new Promise((_, rej) => {
    t = setTimeout(() => rej(new Error(tt('The speaker did not answer in time; the change may not be saved. Check the connection and save again.',
      'Der Lautsprecher hat nicht rechtzeitig geantwortet; die Änderung ist womöglich nicht gespeichert. Verbindung prüfen und erneut speichern.'))), SAVE_WAIT_MS);
  });
  return Promise.race([p, late]).finally(() => clearTimeout(t));
}
function saver(id, fn, okMsg = tt('Saved', 'Gespeichert')) {
  const b = $('#' + id); if (!b) return;
  SAVERS = SAVERS.filter(x => x.id !== id);
  b.classList.add('card-save');
  b.onclick = () => act(async () => { await inTime(fn()); dirtySavers.delete(id); dropUndo(id); showSavebar(); }, okMsg);
  SAVERS.push({ id, b, fn });
}
const scopesOf = b => b.dataset.scope ? $$(b.dataset.scope) : [b.closest('.card') || $('#view')];
const currentSavers = () => SAVERS.map(s => s.id);
function markDirtyIds(ids) { ids.forEach(id => dirtySavers.add(id)); if (ids.length) dirty = true; showSavebar(); }
function markDirty(el) {
  if (!el || el.closest('[data-nodirty]')) return;
  const f = el.closest('[data-for]');
  markDirtyIds(f ? f.dataset.for.split(' ') : SAVERS.filter(s => scopesOf(s.b).some(sc => sc.contains(el))).map(s => s.id));
}
function showSavebar() {
  const n = [...dirtySavers].filter(id => SAVERS.some(s => s.id === id)).length;
  $('#savebar').hidden = !n;
  $('#sb-n').textContent = n;
}
async function saveAll() {
  const btn = $('#sb-save'); btn.classList.add('is-busy');
  try {
    for (const id of [...dirtySavers]) {
      const s = SAVERS.find(x => x.id === id);
      if (s) await inTime(s.fn());
      dirtySavers.delete(id);
    }
    dropUndo();
    toast(tt('Saved', 'Gespeichert'), 'ok');
    dirty = false; draft = {}; await refresh().catch(() => {}); renderAll(); // gespeichert bleibt gespeichert, auch ohne neuen Status
  } catch (e) { toast(friendly(e.message), 'error'); }
  btn.classList.remove('is-busy'); showSavebar();
}
function discardAll() { dropUndo(); dirtySavers.clear(); dirty = false; draft = {}; renderAll(); }
const unsaved = () => [...dirtySavers].some(id => SAVERS.some(s => s.id === id));
// Eingaben in der Ansicht, die noch nicht gespeichert sind: dann nichts von außen neu zeichnen. dirty allein reicht nicht,
// jede gelungene Speicherung setzt es zurück, auch wenn ein weiterer Bereich danach scheitert.
const editing = () => dirty || unsaved();
window.addEventListener('beforeunload', e => { if (unsaved()) { e.preventDefault(); e.returnValue = ''; } });

const SRC = { spotify: 'Spotify', upnp: 'UPnP/DLNA', cast: 'Cast', airplay: 'AirPlay', bluetooth: 'Bluetooth', sendspin: 'Sendspin', tidal: 'Tidal', snapcast: 'Snapcast', radio: ['Web radio', 'Webradio'], alarm: ['Alarm', 'Wecker'], announce: ['Announcement', 'Durchsage'], briefing: 'Briefing', measure: ['Room measurement', 'Raummessung'] };
const srcName = n => { const v = SRC[n]; return Array.isArray(v) ? T(v[0], v[1]) : esc(v || n); };
const srcNameT = n => { const v = SRC[n]; return Array.isArray(v) ? tt(v[0], v[1]) : (v || n); };

const VSTATE = { off: ['off', 'aus'], idle: ['waiting for the wake word', 'wartet auf das Aktivierungswort'], listening: ['listening …', 'hört zu …'], thinking: ['thinking …', 'denkt nach …'], speaking: ['answering', 'antwortet'] };
function voiceHTML(head = true) {
  const v = S.voice || { state: 'off' };
  const st = v.state === 'idle' && (CFG.settings.voice || {}).mode === 'button' ? T('ready (button)', 'bereit (Taste)') : T(...(VSTATE[v.state] || [v.state, v.state]));
  return `${head ? `<h3>${T('Voice assistant', 'Sprachassistent')}</h3>` : ''}
    <p class="mono">${v.state === 'off' ? T('off', 'aus') : v.connected ? st : T('Home Assistant not connected', 'Home Assistant nicht verbunden')}${v.muted ? ' · ' + T('microphone off', 'Mikrofon aus') : ''}</p>
    ${v.lastHeard ? `<p><b class="muted">${T('Heard', 'Gehört')}:</b> ${esc(v.lastHeard)}<br><b class="muted">${T('Answer', 'Antwort')}:</b> ${esc(v.lastAnswer || '–')}</p>` : ''}
    ${v.error ? `<p class="small">${esc(say(v, 'error'))}</p>` : ''}`;
}

// alle Länder nach ISO 3166-1 (und Kosovo, XK, wie bei radio-browser.info), für die Sendersuche
const COUNTRIES = ('AD AE AF AG AI AL AM AO AQ AR AS AT AU AW AX AZ BA BB BD BE BF BG BH BI BJ BL BM BN BO BQ BR BS BT BV BW BY BZ CA CC CD ' +
  'CF CG CH CI CK CL CM CN CO CR CU CV CW CX CY CZ DE DJ DK DM DO DZ EC EE EG EH ER ES ET FI FJ FK FM FO FR GA GB GD GE GF ' +
  'GG GH GI GL GM GN GP GQ GR GS GT GU GW GY HK HM HN HR HT HU ID IE IL IM IN IO IQ IR IS IT JE JM JO JP KE KG KH KI KM KN ' +
  'KP KR KW KY KZ LA LB LC LI LK LR LS LT LU LV LY MA MC MD ME MF MG MH MK ML MM MN MO MP MQ MR MS MT MU MV MW MX MY MZ NA ' +
  'NC NE NF NG NI NL NO NP NR NU NZ OM PA PE PF PG PH PK PL PM PN PR PS PT PW PY QA RE RO RS RU RW SA SB SC SD SE SG SH SI ' +
  'SJ SK SL SM SN SO SR SS ST SV SX SY SZ TC TD TF TG TH TJ TK TL TM TN TO TR TT TV TW TZ UA UG UM US UY UZ VA VC VE VG VI ' +
  'VN VU WF WS XK YE YT ZA ZM ZW').split(' ');
const countryName = c => { try { return new Intl.DisplayNames([document.documentElement.lang || 'en'], { type: 'region' }).of(c); } catch (e) { return c; } };
// nach Namen in der Sprache der Oberfläche sortiert
const countriesByName = () => COUNTRIES.map(c => [c, countryName(c)]).sort((a, b) => a[1].localeCompare(b[1]));

const browserTZ = () => { try { return Intl.DateTimeFormat().resolvedOptions().timeZone || ''; } catch (e) { return ''; } };
// alle Zeitzonen, die der Browser kennt (ältere Browser: eine kurze Liste)
const timeZones = () => { try { return Intl.supportedValuesOf('timeZone'); } catch (e) { return ['UTC', 'America/New_York', 'America/Chicago', 'America/Denver', 'America/Los_Angeles', 'America/Sao_Paulo', 'Europe/London', 'Europe/Paris', 'Europe/Berlin', 'Africa/Lagos', 'Africa/Johannesburg', 'Asia/Kolkata', 'Asia/Shanghai', 'Asia/Tokyo', 'Australia/Sydney']; } };
const DAYS = [[1, 'Mo', 'Mo'], [2, 'Tu', 'Di'], [3, 'We', 'Mi'], [4, 'Th', 'Do'], [5, 'Fr', 'Fr'], [6, 'Sa', 'Sa'], [0, 'Su', 'So']];

// Suche im Netz (mDNS) und Treffer als Chips, die ein Feld füllen
async function discoverInto(kind, box, fill) {
  box.innerHTML = `<span class="small">${T('Searching the network …', 'Suche im Netz …')}</span>`;
  try {
    const r = await api('/api/discover?kind=' + kind);
    box.innerHTML = r.length ? `<div class="chips">${r.map((f, i) => `<button type="button" class="chip is-filter" data-found="${i}">${esc(f.name)} · ${esc(f.url || f.host + ':' + f.port)}</button>`).join('')}</div>`
      : `<span class="small">${T('Nothing found (the router may not pass mDNS on). Enter it by hand.', 'Nichts gefunden (der Router reicht mDNS evtl. nicht weiter). Von Hand eintragen.')}</span>`;
    $$('[data-found]', box).forEach(b => b.onclick = () => { fill(r[+b.dataset.found]); $$('[data-found]', box).forEach(x => x.setAttribute('aria-pressed', x === b)); });
  } catch (e) { box.innerHTML = `<span class="small">${esc(friendly(e.message))}</span>`; }
}

// Dienste, die eine geänderte Einstellung nur beim Start lesen (# uses in ihrem Skript): Hinweis mit Neustart-Knopf
let needRestart = [];
const restartSvcs = () => (S.sys.services || []).filter(v => v.running && (v.uses || '').split(/\s+/).some(k => needRestart.includes(k)));
function renderRestart() {
  const box = $('#restart'), list = needRestart.length ? restartSvcs() : [];
  if (!list.length) { box.innerHTML = ''; return; }
  box.innerHTML = `<div class="callout callout-warn"><b>${T('Restart needed', 'Neustart nötig')}:</b> ${T('the change applies after restarting', 'die Änderung gilt nach dem Neustart von')} ${list.map(v => sayT(v, 'title')).join(', ')}.
    <div class="row" style="margin-top:.6rem"><button class="btn btn-accent btn-sm" id="rs-go">${ico('restart')}${T('Restart now', 'Jetzt neu starten')}</button><button class="btn btn-quiet btn-sm" id="rs-later">${T('Later', 'Später')}</button></div></div>`;
  $('#rs-go').onclick = () => act(async () => { for (const v of list) await api('/api/services/restart', 'POST', { name: v.name }); needRestart = []; renderRestart(); }, tt('Restarting, back within 30 s', 'Startet neu, in 30 s wieder da'));
  $('#rs-later').onclick = () => { needRestart = []; renderRestart(); };
}
function needsRestart(keys) { needRestart = [...new Set([...needRestart, ...keys])]; renderRestart(); }
