'use strict';
// Start: erste Einrichtung, Lautstärke und was läuft, Zustand der Verbindungen, Timer und Wecker.

// ---------------------------------------------------------------- Ansichten
function viewOverview() {
  return `${fr ? firstRunHTML() : ''}
  <div id="c-warn"></div>
  <section class="hero" aria-label="${tt('Playback', 'Wiedergabe')}">
    <div class="dial" id="c-ring"></div>
    <div class="np" id="c-play"></div>
  </section>
  <div class="health" id="c-health"></div>
  <div class="grid">
    <div class="card" id="c-time"></div>
    <div class="card hidden" id="c-now"></div>
    <div class="card hidden" id="c-voice"></div>
  </div>`;
}

// Leuchtring: 12 LEDs wie am Lautsprecher, innen ein Bogen für die genaue Lautstärke
const RING_R = 92, LED_R = 5.2;
function ringHTML() {
  const s = S, v = s.volumeKnown ? s.volume : 0, lit = Math.round(v / 100 * 12);
  const leds = Array.from({ length: 12 }, (_, i) => {
    const a = (i * 30 - 90) * Math.PI / 180;
    return `<circle class="led${i < lit ? ' on' : ''}" cx="${(100 + RING_R * Math.cos(a)).toFixed(1)}" cy="${(100 + RING_R * Math.sin(a)).toFixed(1)}" r="${LED_R}"/>`;
  }).join('');
  return `<div class="beacon"><svg class="ring" viewBox="0 0 200 200" aria-hidden="true">${leds}<circle class="track" cx="100" cy="100" r="74"/>
      <circle class="arc" cx="100" cy="100" r="74" pathLength="100" stroke-dasharray="${v} 100" transform="rotate(-90 100 100)"/></svg>
    <div class="beacon-core"><span class="beacon-vol">${s.volumeKnown ? s.volume : '–'}</span><span class="beacon-lbl">${s.muted ? T('muted', 'stumm') : T('volume', 'Lautstärke')}</span></div></div>
      <div class="beacon-ctl"><button type="button" class="btn btn-outline" id="vm" aria-label="${tt('Quieter', 'Leiser')}">−</button>
        <button type="button" class="btn btn-outline" id="mute" aria-pressed="${!!s.muted}" aria-label="${tt('Mute', 'Stumm')}">${ico(s.muted ? 'mute' : 'vol')}</button>
        <button type="button" class="btn btn-outline" id="vp" aria-label="${tt('Louder', 'Lauter')}">+</button></div>`;
}
// Was läuft: der Player von afterpartyd (Radio, Wecker, Briefing) oder die erste aktive Quelle
const stPill = st => `<span class="pill" data-state="${st === 'playing' ? 'applied' : 'off'}">${stateLabel(st)}</span>`;
function alarmNowHTML(al) {
  return `<div class="callout callout-warn"><b>${al.state === 'ringing' ? T('Alarm ringing', 'Wecker klingelt') : T('Alarm snoozed', 'Wecker geschlummert')}:</b> ${esc(al.name)}
    <div class="row" style="margin-top:.6rem"><button class="btn btn-accent btn-sm" id="a-stop">${ico('stop')}${T('Stop alarm', 'Wecker aus')}</button>
    ${al.state === 'ringing' ? `<button class="btn btn-outline btn-sm" id="a-snooze">${ico('snooze')}${T('Snooze', 'Schlummern')}</button>` : ''}</div></div>`;
}
function playerNowHTML(pl) {
  return `<div class="np-src">${ico(pl.kind === 'radio' ? 'radio' : 'music')}<span>${esc(pl.name)}</span>${stPill(pl.state)}</div>
    <div class="np-title">${esc(pl.title || pl.name)}</div>
    <div class="row"><button class="btn btn-outline btn-sm" id="p-stop">${ico('stop')}${T('Stop', 'Stopp')}</button></div>`;
}
function btControlsHTML(src) {
  const on = src.state === 'playing';
  return `<div class="row"><button class="btn btn-outline btn-sm" data-btc="${on ? 'pause' : 'play'}">${ico(on ? 'pause' : 'play')}${on ? T('Pause', 'Pause') : T('Play', 'Abspielen')}</button><button class="btn btn-outline btn-sm" data-btc="next">${ico('next')}${T('Next', 'Weiter')}</button></div>`;
}
function sourceNowHTML(src) {
  const meta = [src.artist, src.album].filter(Boolean).map(esc).join(' · ');
  return `<div class="np-src">${ico('music')}<span>${srcName(src.name)}</span>${stPill(src.state)}</div>
    <div class="np-title">${src.title ? esc(src.title) : srcName(src.name)}</div>${meta ? `<div class="np-sub">${meta}</div>` : ''}
    ${src.name === 'bluetooth' ? btControlsHTML(src) : ''}`;
}
function idleNowHTML() {
  const R = CFG.settings.radio;
  return `<div class="np-idle">${T('Nothing is playing', 'Es spielt nichts')}</div>
    <p class="np-sub">${T('Play from Spotify, AirPlay, Cast, UPnP, Bluetooth or Music Assistant, or start a station here.', 'Spiel über Spotify, AirPlay, Cast, UPnP, Bluetooth oder Music Assistant ab, oder starte hier einen Sender.')}</p>
    ${R.length ? `<div class="chips">${R.slice(0, 5).map((r, i) => `<button class="chip" data-fav="${i}">${ico('play')}${esc(r.name)}</button>`).join('')}</div>` : `<p><a href="#/listen/radio">${T('Add web radio stations', 'Webradio-Sender hinzufügen')}</a></p>`}`;
}
function playToolsHTML() {
  const s = S, o = s.output, v = s.voice;
  return `${o && o.id !== 'default' ? `<p class="np-sub small">${T('Output', 'Ausgabe')}: ${esc(o.name)}${o.ok ? '' : ' — ' + T('not connected', 'nicht verbunden')}</p>` : ''}
    <div class="vol-line"><label class="sr-only" for="vol">${tt('Volume', 'Lautstärke')}</label><input id="vol" type="range" min="0" max="100" value="${s.volume}" ${rangeFill(s.volume, 0, 100)}><output class="range-out" id="vol-out" for="vol">${s.volume}</output></div>
    <div class="row"><button class="btn btn-outline btn-sm" id="br-go">${ico('sun')}${T('Play briefing', 'Briefing abspielen')}</button>
      ${v && v.state !== 'off' ? `<button class="btn btn-outline btn-sm" id="vo-go" ${v.connected && !v.muted ? '' : 'disabled'}>${ico('mic')}${T('Listen', 'Zuhören')}</button>` : ''}</div>`;
}
function playHTML() {
  const s = S, list = s.sources || [], src = list.find(x => x.state === 'playing') || list[0];
  const now = s.player.kind ? playerNowHTML(s.player) : src ? sourceNowHTML(src) : idleNowHTML();
  return (s.alarm.active ? alarmNowHTML(s.alarm) : '') + now + playToolsHTML();
}
// Alle Quellen, nur wenn mehr als eine etwas meldet (sonst steht alles schon oben)
function nowHTML() {
  const list = S.sources || [];
  return `<h3>${T('All sources', 'Alle Quellen')}</h3><div class="list">${list.map(x => `<div class="item"><div>
      <div class="t">${x.title ? esc(x.title) : srcName(x.name)}</div>
      <div class="s">${srcName(x.name)}${x.artist ? ' · ' + esc(x.artist) : ''}${x.album ? ' · ' + esc(x.album) : ''} · ${stateLabel(x.state)}</div></div>
      <div class="row">${x.muted ? `<span class="pill" data-state="pending">${T('paused (other source)', 'pausiert (andere Quelle)')}</span>` : ''}</div></div>`).join('')}</div>`;
}

// ---------------------------------------------------------------- Zustand der Verbindungen
// hc(Ziel, Symbol, Titel, Zeile, Zustand ok|warn|bad|info|off)
const hc = (href, icon, title, line, st) => `<a class="hc" href="${href}" data-state="${st}">${ico(icon)}<b>${title}</b><span>${line}</span></a>`;
const wakeName = n => esc(((wakeList && wakeList.models.find(m => m.name === n)) || {}).phrase || n.replace(/_/g, ' ').replace(/\b\w/g, c => c.toUpperCase()));
function healthHA() {
  const e = S.esphome || {};
  if (e.connected) return ['ok', T('Connected via ESPHome', 'Verbunden über ESPHome')];
  if (e.on && e.paired) return ['warn', T('Waiting for Home Assistant', 'Wartet auf Home Assistant')];
  if (e.on) return ['off', T('Ready to add', 'Bereit zum Hinzufügen')];
  if (e.off) return ['off', T('Not used', 'Nicht genutzt')];
  return e.error ? ['bad', T('ESPHome is off', 'ESPHome ist aus')] : ['off', T('Not set up', 'Nicht eingerichtet')];
}
function healthMA() {
  const svc = (S.sys.services || []).find(x => x.group === 'sendspin'), src = (S.sources || []).find(x => x.name === 'sendspin');
  if (src && src.state === 'playing') return ['ok', T('Playing', 'Spielt')];
  if (!svc || !svc.enabled) return ['off', T('Sendspin is off', 'Sendspin ist aus')];
  if (svc.missing) return ['warn', T('Not installed', 'Nicht installiert')];
  if (svc.failing) return ['bad', T('Keeps failing', 'Fällt wiederholt aus')];
  return svc.running ? ['ok', T('Ready (Sendspin)', 'Bereit (Sendspin)')] : ['warn', T('Not running', 'Läuft nicht')];
}
function healthWifi() {
  const w = S.wifi || {};
  if (!w.rssi) return ['off', T('No signal data', 'Keine Signaldaten')];
  const q = w.rssi >= -60 ? ['ok', 'Strong', 'Stark'] : w.rssi >= -70 ? ['ok', 'Good', 'Gut'] : w.rssi >= -80 ? ['warn', 'Weak', 'Schwach'] : ['bad', 'Very weak', 'Sehr schwach'];
  const st = w.good === false && q[0] === 'ok' ? 'warn' : q[0];
  return [st, `${T(q[1], q[2])} · ${w.rssi} dBm · ${band(w.freq)}`];
}
function healthUpdate() {
  const u = S.update || {};
  if (u.rolledBack) return ['warn', T('Last update rolled back', 'Letztes Update zurückgenommen')];
  if (u.busy) return ['info', esc(say(u, 'message')) || T('Updating …', 'Wird aktualisiert …')];
  if (u.available) return ['info', T('Update available', 'Update verfügbar') + (u.latest ? ': ' + esc(u.latest) : '')];
  if (u.pending) return ['info', T('Watching the new version', 'Neue Version unter Beobachtung')];
  return u.latest ? ['ok', T('Up to date', 'Aktuell')] : ['off', u.channel === 'beta' ? T('Beta channel', 'Beta-Kanal') : T('Stable channel', 'Stabiler Kanal')];
}
function healthWake() {
  const V = CFG.settings.voice || {}, v = S.voice || {};
  if (!v.state || v.state === 'off') return ['off', T('Voice assistant off', 'Sprachassistent aus')];
  const st = v.connected ? (v.muted ? 'warn' : 'ok') : 'warn';
  if (v.muted) return [st, T('Microphone off', 'Mikrofon aus')];
  if (V.mode === 'button') return [st, T('Button only', 'Nur per Taste')];
  const w = wakeSlotsOf(V);
  return [st, w.length ? w.map(wakeName).join(', ') : T('No wake word (button only)', 'Kein Aktivierungswort (nur Taste)')];
}
function healthBT() {
  const agent = (S.sys.services || []).find(v => v.process === 'btagent'), src = (S.sources || []).find(x => x.name === 'bluetooth');
  if (S.sys.services && S.sys.services.length && !(agent && agent.enabled && !agent.missing)) return ['off', T('Off', 'Aus')];
  if (src && src.state === 'playing') return ['ok', T('Playing', 'Spielt')];
  if (S.btMode === 'always') return ['info', T('Always visible', 'Immer sichtbar')];
  if (S.bluetooth.open) return ['info', T('Pairing open', 'Kopplung offen')];
  return ['ok', T('Ready', 'Bereit')];
}
function healthHTML() {
  const u = S.update || {};
  const [ha, haL] = healthHA(), [ma, maL] = healthMA(), [wf, wfL] = healthWifi(), [up, upL] = healthUpdate(), [wk, wkL] = healthWake(), [bt, btL] = healthBT();
  const bad = (S.sys.services || []).filter(v => v.failing);
  return (bad.length ? hc('#/system/services', 'bell', T('Problems', 'Probleme'), T('Keeps failing: ', 'Fällt wiederholt aus: ') + bad.map(v => sayT(v, 'title')).join(', '), 'bad') : '')
    + hc('#/ha', 'ha', 'Home Assistant', haL, ha)
    + hc('#/system/services', 'music', 'Music Assistant', maL, ma)
    + hc('#/network/wifi', 'wifi', T('Wi-Fi', 'WLAN'), wfL, wf)
    + hc('#/system/maint', 'update', T('Version', 'Version') + ' ' + esc(u.current || CFG.version || ''), upL, up)
    + hc('#/ha', 'mic', T('Wake words', 'Aktivierungswörter'), wkL, wk)
    + hc('#/speaker/output', 'bt', 'Bluetooth', btL, bt);
}

function warnHTML() {
  const w = [], c = S.clock || {}, u = S.update || {};
  if (c.checked && !c.error && !c.synced) w.push(T(`The speaker clock is off by ${Math.round(c.offsetMs / 1000)} s; alarms may ring at the wrong time.`, `Die Uhr des Lautsprechers geht ${Math.round(c.offsetMs / 1000)} s falsch; Wecker klingeln dann zur falschen Zeit.`));
  if (u.rolledBack) w.push(T('The last update was rolled back because a service kept failing. See <a href="#/system/maint">Backup & update</a>.', 'Das letzte Update wurde zurückgenommen, weil ein Dienst wiederholt ausfiel. Siehe <a href="#/system/maint">Sicherung & Update</a>.'));
  if (S.webDefaultPassword && !fr) w.push(T('The web interface still uses the default password. <a href="#/system/access">Set your own</a>.', 'Die Weboberfläche nutzt noch das Standardpasswort. <a href="#/system/access">Eigenes setzen</a>.'));
  return w.map(x => `<div class="callout callout-warn">${x}</div>`).join('') + (typeof eraseResultHTML === 'function' ? eraseResultHTML(false) : ''); // aus pages/settings.js
}
function timeHTML() {
  const s = S;
  return `
    <h3>${T('Timers & alarms', 'Timer & Wecker')}</h3>
    <p>${T('Next alarm', 'Nächster Wecker')}: <b>${s.nextAlarm ? esc(s.nextAlarmName) + ', ' + fmtTime(s.nextAlarm) : T('none', 'keiner')}</b>${s.nextAlarm ? '' : ` · <a href="#/listen/alarms">${(CFG.settings.alarms || []).length ? T('Alarms', 'Wecker') : T('Set an alarm', 'Wecker anlegen')}</a>`}</p>
    <div class="list" id="c-tlist"></div>
    <div class="field"><span class="field-label">${T('Start a timer', 'Timer starten')}</span>
      <div class="chips">${[1, 5, 10, 15, 30, 60].map(m => `<button class="chip" data-quick="${m}">${m} min</button>`).join('')}</div></div>
    <div class="field"><span class="field-label"><span id="c-sleep"></span></span>
      <div class="chips">${[15, 30, 45, 60, 90].map(m => `<button class="chip" data-sleep="${m}">${m} min</button>`).join('')}<button class="chip hidden" data-sleep="0">${T('Off', 'Aus')}</button></div></div>`;
}
function timerListHTML() {
  const timers = S.timers.map(t => `<div class="item"><div><div class="t">${esc(t.name) || T('Timer', 'Timer')}</div><div class="s">${fmtDur(t.remaining)} / ${fmtDur(t.total)}</div>
      <div class="bar"><i style="width:${t.total ? (100 - 100 * t.remaining / t.total) : 0}%"></i></div></div>
      <button class="btn btn-outline btn-sm" data-tcancel="${esc(t.id)}" aria-label="${tt('Cancel timer', 'Timer abbrechen')} ${esc(t.name)}">${ico('trash')}</button></div>`).join('');
  return timers || `<p class="small">${T('No timer running.', 'Kein Timer läuft.')}</p>`;
}
// Text des Kopplungsknopfs: die Dauer des Fensters meldet btagent (bluetooth.window, Sekunden)
function pairLabel(bt) {
  if (bt.open) return T('Close pairing', 'Kopplung schließen');
  const m = Math.round((bt.window || 0) / 60);
  return !m ? T('Open pairing', 'Kopplung öffnen') : m === 1 ? T('Open pairing for 1 minute', 'Kopplung für 1 Minute öffnen')
    : T(`Open pairing for ${m} minutes`, `Kopplung für ${m} Minuten öffnen`);
}
// Bluetooth ausgeschaltet (Dienstgruppe "bluetooth"): dann lässt sich die Kopplung nicht öffnen
const btOff = () => { const bs = (S.sys.services || []).filter(v => v.group === 'bluetooth'); return bs.length > 0 && bs.every(v => !v.enabled); };
function btText(bt) {
  if (btOff()) return T('Bluetooth is off. Switch it on under <a href="#/system/services">Services</a>.', 'Bluetooth ist aus. Unter <a href="#/system/services">Dienste</a> einschalten.');
  if (S.btMode === 'always') return T('Always visible and ready to pair.', 'Immer sichtbar und koppelbereit.');
  if (bt.open) return T('Pairing is <b>open</b>: pair your phone now. It closes once a device connects.', 'Kopplung ist <b>offen</b>: jetzt das Handy koppeln. Sie schließt, sobald sich ein Gerät verbindet.');
  return can('buttons') ? T('Hidden. Press the Bluetooth button on the speaker or open pairing here.', 'Unsichtbar. Bluetooth-Taste am Lautsprecher drücken oder hier die Kopplung öffnen.')
    : T('Hidden. Open pairing here or in Home Assistant.', 'Unsichtbar. Hier oder in Home Assistant die Kopplung öffnen.');
}
// Teil Ausgabe; Klick am Kasten #c-bt überlebt das Nachführen
function btHTML() {
  const bt = S.bluetooth, pair = S.btMode === 'always' || btOff() ? '' : `<div class="row"><button class="btn btn-outline btn-sm" id="bt-toggle">${ico('bt')}${pairLabel(bt)}</button>${hp(['Opening it disconnects a connected phone; paired phones reconnect by themselves.', 'Das Öffnen trennt ein verbundenes Handy; gekoppelte Handys verbinden sich selbst wieder.'], tt('Pairing', 'Kopplung'))}</div>`;
  return `<h3>${T('Bluetooth pairing', 'Bluetooth-Kopplung')}</h3><p>${btText(bt)}</p>${pair}`;
}
const btPairHTML = () => `<div class="card" id="c-bt">${btHTML()}</div>`;
function bindBtPair() { const c = $('#c-bt'); if (c) c.onclick = e => { if (e.target.closest('#bt-toggle')) act(() => api('/api/bluetooth/pairing', 'POST', { action: 'toggle' })); }; }
const linkStatusHTML = () => S.device && !S.device.link ? '' : `<div class="status" data-state="${S.wamp ? 'ok' : 'bad'}"><span class="name">${esc((S.device && S.device.link) || 'audio-ui (WAMP)')}</span><span class="row">${S.wamp ? T('connected', 'verbunden') : T('not connected', 'nicht verbunden')}</span></div>`;
function devHTML() {
  const s = S;
  return `<h3>${T('This speaker', 'Dieser Lautsprecher')}</h3><div class="grid kpis">
    ${kpi(Math.round(s.sys.tempC) + ' °C', 'Temperature', 'Temperatur')}${kpi(s.sys.dataFreeMB + ' MB', 'Free storage', 'Freier Speicher')}
    ${kpi(fmtUp(s.sys.uptimeSecs), 'Uptime', 'Laufzeit')}${kpi(s.wifi.txFailPct >= 0 ? s.wifi.txFailPct + ' %' : '–', 'Wi-Fi send errors', 'WLAN-Sendefehler')}</div>`;
}
function fillOverview() {
  const s = S;
  patch($('#c-warn'), warnHTML());
  const ring = $('#c-ring');
  ring.classList.toggle('is-muted', !!s.muted);
  ring.classList.toggle('is-playing', (s.sources || []).some(x => x.state === 'playing') || (s.player && s.player.state === 'playing'));
  patch(ring, ringHTML());
  patch($('#c-play'), playHTML());
  patch($('#c-health'), healthHTML());
  const many = (s.sources || []).length > 1;
  $('#c-now').classList.toggle('hidden', !many);
  if (many) patch($('#c-now'), nowHTML());
  $('#c-voice').classList.toggle('hidden', !(s.voice && s.voice.state !== 'off'));
  patch($('#c-voice'), voiceHTML());
  // Timer-Karte: Gerüst und Knöpfe bleiben stehen, nur Liste und Schlummer-Zeile zählen (jede Sekunde) herunter
  patch($('#c-time'), timeHTML());
  patch($('#c-tlist'), timerListHTML());
  patch($('#c-sleep'), `${T('Sleep timer', 'Schlummertimer')}: ${s.sleepSecs ? fmtDur(s.sleepSecs) : T('off', 'aus')}`);
  $$('[data-sleep="0"]').forEach(b => b.classList.toggle('hidden', !s.sleepSecs));
  bindOverview();
}
function bindOverview() {
  const vol = $('#vol');
  if (vol) {
    vol.oninput = () => { dragging = true; $('#vol-out').textContent = vol.value; };
    // released where it started: no change event, the page would stay frozen
    vol.onpointerup = vol.onpointercancel = vol.onblur = () => { dragging = false; };
    vol.onchange = () => { dragging = false; vol.blur(); act(() => api('/api/volume', 'POST', { volume: +vol.value })); };
  }
  $$('[data-fav]').forEach(b => b.onclick = () => act(() => api('/api/radio/play', 'POST', { index: +b.dataset.fav })));
  const f = (id, fn) => { const e = $(id); if (e) e.onclick = fn; };
  f('#mute', () => act(() => api('/api/mute', 'POST', { muted: !S.muted })));
  f('#vm', () => act(() => api('/api/volume', 'POST', { delta: -5 })));
  f('#vp', () => act(() => api('/api/volume', 'POST', { delta: 5 })));
  f('#a-stop', () => act(() => api('/api/alarm/stop', 'POST', {})));
  f('#a-snooze', () => act(() => api('/api/alarm/snooze', 'POST', {})));
  f('#p-stop', () => act(() => api('/api/radio/stop', 'POST', {})));
  $$('[data-quick]').forEach(b => b.onclick = () => act(() => api('/api/timers', 'POST', { seconds: b.dataset.quick * 60 }), tt('Timer started', 'Timer gestartet')));
  $$('[data-tcancel]').forEach(b => b.onclick = () => act(() => api('/api/timers/cancel', 'POST', { id: b.dataset.tcancel }), tt('Timer cancelled', 'Timer abgebrochen')));
  $$('[data-btc]').forEach(b => b.onclick = () => act(() => api('/api/bluetooth/control', 'POST', { action: b.dataset.btc })));
  $$('[data-sleep]').forEach(b => b.onclick = () => act(() => api('/api/sleep', 'POST', { minutes: +b.dataset.sleep }), +b.dataset.sleep ? tt('Sleep timer set', 'Schlummertimer gesetzt') : tt('Sleep timer off', 'Schlummertimer aus')));
  f('#br-go', () => act(() => api('/api/briefing/start', 'POST', {}), tt('Briefing starts', 'Briefing beginnt')));
  f('#vo-go', () => act(() => api('/api/voice/listen', 'POST', {})));
}

// Übersicht und Anzeigen, die sich laufend ändern, ohne Eingaben zu stören
function tickOverview() {
  const focus = document.activeElement;
  if (dragging || !$('#c-play')) return; // Seite noch nicht gezeichnet (erster Status vor dem ersten Zeichnen)
  if (focus && focus.id === 'vol') { // Regler behält nach dem Loslassen den Fokus: nur Wert und Anzeige nachführen
    if (+focus.value !== S.volume) { focus.value = S.volume; fillRange(focus); $('#vol-out').textContent = S.volume; }
    patch($('#c-ring'), ringHTML()); bindOverview();
    return;
  }
  fillOverview(); // schreibt nur Bereiche, deren Inhalt sich geändert hat
}

// ---------------------------------------------------------------- Erste Einrichtung
// setupDone = false, oder Standardpasswort ohne HA/MA; #/setup öffnet sie. Passwort zuletzt (meldet ab).
const FR_KEY = 'lf-firstrun-off';
const FR_STEPS = [['pw', 'Password', 'Passwort'], ['link', 'Connect', 'Anbinden'], ['name', 'Name', 'Name'], ['done', 'Done', 'Fertig']];
const FR_LINKS = [['esphome', 'With Home Assistant', 'Mit Home Assistant'], ['none', 'No Home Assistant', 'Ohne Home Assistant']];
let fr = null; // { step, pw, cur, link, name }
const frDone = async () => { await api('/api/settings/setup', 'PUT', { done: true }); frOff(true); fr = null; };
const frOff = on => { try { if (on) localStorage.setItem(FR_KEY, '1'); return localStorage.getItem(FR_KEY) === '1'; } catch (e) { return false; } };
const frWanted = () => CFG.settings.setupDone === false || (!!S.webDefaultPassword && healthHA()[0] !== 'ok' && healthMA()[0] !== 'ok' && !frOff());
function firstRunOpen(force) {
  if (fr || !(force || frWanted())) return;
  const H = CFG.settings.homeAssistant || {};
  fr = { step: S.webDefaultPassword ? 0 : 1, pw: '', cur: '', link: H.url || (S.esphome || {}).on ? 'esphome' : 'none', name: CFG.device.name };
}
function frStepHTML(k) {
  if (k === 'pw') return `<p>${T('Choose your own password for this page; the default one is known to everyone.', 'Wähle ein eigenes Passwort für diese Seite; das voreingestellte kennt jeder.')}</p>
    ${fld('fr-cur', 'Password you signed in with', 'Passwort, mit dem du dich angemeldet hast', fr.cur, 'type="password" autocomplete="current-password"')}
    ${fld('fr-pw', 'New password (at least 6 characters)', 'Neues Passwort (mindestens 6 Zeichen)', fr.pw, 'type="password" autocomplete="new-password" minlength="6"')}`;
  if (k === 'link') return `<fieldset class="choices"><legend>${T('How do you want to use the speaker?', 'Wie möchtest du den Lautsprecher nutzen?')}${hp('halink')}</legend>
    ${FR_LINKS.map(([v, en, de]) => `<label class="choice"><input type="radio" name="fr-link" value="${v}" ${fr.link === v ? 'checked' : ''}>${T(en, de)}</label>`).join('')}</fieldset>`;
  if (k === 'name') return fld('fr-name', 'Name', 'Name', fr.name, '', 'devname');
  return `<p>${T('“Finish” saves it all.', '„Fertig“ speichert alles.')}</p>${fr.pw ? hint('New password: you sign in again afterwards.', 'Neues Passwort: danach meldest du dich neu an.') : ''}
    ${fr.link === 'none' ? '' : hint('Next: Home Assistant finds the speaker by itself. Click Add there and pick the room.', 'Danach: Home Assistant findet den Lautsprecher von selbst. Dort auf Hinzufügen klicken und den Raum wählen.')}`;
}
function firstRunHTML() {
  const k = FR_STEPS[fr.step][0];
  return `<section class="card firstrun" id="c-fr" data-nodirty aria-labelledby="fr-h"><h2 id="fr-h" tabindex="-1">${T('Set up the speaker', 'Lautsprecher einrichten')}</h2>
    <ol class="steps is-row">${FR_STEPS.map(([, en, de], i) => `<li ${i < fr.step ? 'class="is-done"' : ''} ${i === fr.step ? 'aria-current="step"' : ''}>${T(en, de)}</li>`).join('')}</ol>
    ${frStepHTML(k)}
    <div class="row between"><button class="btn btn-quiet btn-sm" id="fr-close">${T('Not now', 'Nicht jetzt')}</button>
      <div class="row">${fr.step > (S.webDefaultPassword ? 0 : 1) ? `<button class="btn btn-outline btn-sm" id="fr-back">${T('Back', 'Zurück')}</button>` : ''}
      <button class="btn btn-accent btn-sm" id="fr-next">${k === 'done' ? T('Finish', 'Fertig') : T('Next', 'Weiter')}</button></div></div></section>`;
}
function frKeep() {
  const v = id => { const e = $('#' + id); return e ? e.value.trim() : null; }, l = $('input[name="fr-link"]:checked');
  if (v('fr-pw') !== null) { fr.pw = $('#fr-pw').value; fr.cur = $('#fr-cur').value; }
  if (l) fr.link = l.value;
  if (v('fr-name') !== null) fr.name = v('fr-name') || fr.name;
}
async function frFinish() {
  const { pw, cur } = fr, toHA = fr.link !== 'none';
  if (fr.name !== CFG.device.name) { await api('/api/settings/device', 'PUT', { name: fr.name }); needsRestart(['DEVICE_NAME']); }
  await api('/api/settings/haLink', 'PUT', { link: fr.link });
  await frDone();
  if (pw) { await api('/api/settings/device', 'PUT', { webPassword: pw, currentPassword: cur }); location.reload(); return; }
  await loadCfg();
  if (toHA) location.hash = '#/ha'; else renderAll();
}
function bindFirstRun() {
  if (!fr) return;
  $('#fr-close').onclick = () => act(async () => { await frDone(); await loadCfg(); render('overview'); });
  const b = $('#fr-back'); if (b) b.onclick = () => { frKeep(); fr.step--; render('overview'); };
  $('#fr-next').onclick = async () => {
    frKeep();
    const k = FR_STEPS[fr.step][0];
    if (k === 'pw' && fr.pw && fr.pw.length < 6) { toast(tt('At least 6 characters', 'Mindestens 6 Zeichen'), 'error'); return; }
    if (k === 'pw' && fr.pw) {
      const n = $('#fr-next'); n.disabled = true; // ein zweiter Klick überspränge den nächsten Schritt
      try { await api('/api/confirm', 'POST', { password: fr.cur }); } catch (e) { toast(friendly(e.message), 'error'); n.disabled = false; return; }
      if (!fr) return;
    }
    if (k === 'done') { act(frFinish, tt('Set up', 'Eingerichtet')); return; }
    fr.step++; render('overview'); $('#fr-h').focus();
  };
}

PAGES.overview = {
  view: viewOverview, tick: tickOverview,
  bind: () => { firstRunOpen(false); if (fr && !$('#c-fr')) { render('overview'); return; } bindFirstRun(); fillOverview(); if (!wakeList && (CFG.settings.voice || {}).mode === 'local') loadWakeList().then(() => { if (route === '') patch($('#c-health'), healthHTML()); }); },
};
