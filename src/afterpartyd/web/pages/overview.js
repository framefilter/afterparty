'use strict';
// Seite „overview“ der Weboberfläche: Aufbau, Bedienung und laufende Aktualisierung; trägt sich unten in PAGES ein.

// ---------------------------------------------------------------- Ansichten
function viewOverview() {
  const s = S;
  return `
  <div class="editbar is-sticky vol-strip" data-nodirty><button class="btn btn-outline btn-sm" id="vm2" aria-label="${tt('Quieter', 'Leiser')}">−</button><label class="sr-only" for="vol2">${tt('Volume', 'Lautstärke')}</label><input id="vol2" type="range" min="0" max="100" value="${s.volume}"><output class="range-out" id="vol2-out">${s.volume}</output><button class="btn btn-outline btn-sm" id="vp2" aria-label="${tt('Louder', 'Lauter')}">+</button></div>
  <div id="c-warn"></div>
  <div class="grid">
    <div class="card" data-tier="yellow" id="c-play"></div>
    <div class="card" data-tier="yellow" id="c-now"></div>
    <div class="card" data-tier="cyan" id="c-time"></div>
    <div class="card" id="c-bt"></div>
    <div class="card" id="c-ann"></div>
    <div class="card hidden" data-tier="cyan" id="c-voice"></div>
  </div>
  <h3 class="mono muted small" style="margin:1.6rem 0 .6rem">${T('SERVICES', 'DIENSTE')}</h3>
  <div class="grid kpis" id="c-svc"></div>`;
}
}
function nowHTML() {
  const list = S.sources || [];
  if (!list.length) return `<h3>${T('Now playing', 'Läuft gerade')}</h3><p>${T('Nothing is playing.', 'Es spielt nichts.')}</p>`;
  return `<h3>${T('Now playing', 'Läuft gerade')}</h3><div class="list">${list.map(x => `<div class="item"><div>
      <div class="t">${x.title ? esc(x.title) : srcName(x.name)}</div>
      <div class="s">${srcName(x.name)}${x.artist ? ' · ' + esc(x.artist) : ''}${x.album ? ' · ' + esc(x.album) : ''} · ${stateLabel(x.state)}</div></div>
      <div class="row">${x.muted ? `<span class="pill" data-state="pending">${T('paused (other source)', 'pausiert (andere Quelle)')}</span>` : ''}
      ${x.name === 'bluetooth' ? `<button class="btn btn-outline btn-sm" data-btc="${x.state === 'playing' ? 'pause' : 'play'}" aria-label="${tt('Play/pause', 'Abspielen/Pause')}">${ico(x.state === 'playing' ? 'pause' : 'play')}</button><button class="btn btn-outline btn-sm" data-btc="next" aria-label="${tt('Next', 'Weiter')}">${ico('next')}</button>` : ''}</div></div>`).join('')}</div>`;
}
function warnHTML() {
  const w = [], c = S.clock || {}, u = S.update || {};
  if (c.checked && !c.error && !c.synced) w.push(T(`The speaker clock is off by ${Math.round(c.offsetMs / 1000)} s; alarms may ring at the wrong time.`, `Die Uhr des Lautsprechers geht ${Math.round(c.offsetMs / 1000)} s falsch; Wecker klingeln dann zur falschen Zeit.`));
  if (u.rolledBack) w.push(T('The last update was rolled back because a service kept failing. See Settings > Update.', 'Das letzte Update wurde zurückgenommen, weil ein Dienst wiederholt ausfiel. Siehe Einstellungen > Update.'));
  const bad = (S.sys.services || []).filter(v => v.failing);
  if (bad.length) w.push(T('Keeps failing: ', 'Fällt wiederholt aus: ') + bad.map(v => esc(v.title)).join(', '));
  return w.map(x => `<div class="callout callout-warn" style="margin-bottom:1rem">${x}</div>`).join('');
}
function timeHTML() {
  const s = S;
  return `
    <div class="list" id="c-tlist"></div>
}
function timerListHTML() {
      <div class="bar"><i style="width:${t.total ? (100 - 100 * t.remaining / t.total) : 0}%"></i></div></div>
}
function fillOverview() {
  const s = S;
  const pl = s.player, al = s.alarm;
    <h3>${T('Playback', 'Wiedergabe')}</h3>
    <div class="range field"><label for="vol">${T('Volume', 'Lautstärke')}</label>
      <div class="range-row"><input id="vol" type="range" min="0" max="100" value="${s.volume}"><output class="range-out" id="vol-out">${s.volume}</output></div></div>
    <div class="row">
      ${sw('mute', s.muted, 'Mute', 'Stumm')}
      <button class="btn btn-outline btn-sm" id="vm">−5</button><button class="btn btn-outline btn-sm" id="vp">+5</button>
    </div>
    ${al.active ? `<div class="callout callout-warn"><b>${al.state === 'ringing' ? T('Alarm ringing', 'Wecker klingelt') : T('Alarm snoozed', 'Wecker geschlummert')}:</b> ${esc(al.name)}</div>
      <div class="row"><button class="btn btn-accent btn-sm" id="a-stop">${ico('stop')}${T('Stop', 'Stopp')}</button>
      ${al.state === 'ringing' ? `<button class="btn btn-outline btn-sm" id="a-snooze">${ico('snooze')}${T('Snooze', 'Schlummern')}</button>` : ''}</div>` : ''}
    ${pl.kind ? `<p class="mono">${T('Now playing', 'Läuft')}: <b class="muted">${esc(pl.name)}</b> ${pl.title ? '— ' + esc(pl.title) : ''}<br><span class="small">${stateLabel(pl.state)}</span></p>
      <button class="btn btn-outline btn-sm" id="p-stop">${ico('stop')}${T('Stop', 'Stopp')}</button>` :
      `<p>${T('Sources play through the speaker: Spotify, UPnP/DLNA, Cast, AirPlay, Bluetooth, Sendspin. Web radio, alarms and timers start from here.', 'Quellen spielen über den Lautsprecher: Spotify, UPnP/DLNA, Cast, AirPlay, Bluetooth, Sendspin. Webradio, Wecker und Timer starten hier.')}</p>
      ${CFG.settings.radio.length ? `<div class="chips">${CFG.settings.radio.slice(0, 5).map((r, i) => `<button class="chip is-filter" data-fav="${i}">${ico('play')}${esc(r.name)}</button>`).join('')}</div>` : `<p><a href="#/radio">${T('Add web radio stations', 'Webradio-Sender hinzufügen')}</a></p>`}`}
    ${S.output && S.output.id !== 'default' ? `<p class="mono small">${T('Output', 'Ausgabe')}: <b class="${S.output.ok ? 'muted' : ''}">${esc(S.output.name)}</b>${S.output.ok ? '' : ' — ' + T('not connected', 'nicht verbunden')}</p>` : ''}
    <div class="row"><button class="btn btn-outline btn-sm" id="br-go">${ico('sun')}${T('Briefing', 'Briefing')}</button>
  $('#c-voice').classList.toggle('hidden', !(S.voice && S.voice.state !== 'off'));
  patch($('#c-warn'), warnHTML());
    <p>${T('Plays over the music, which is lowered meanwhile. Home Assistant can send text-to-speech or any audio address.', 'Spielt über die Musik, die solange leiser wird. Home Assistant kann Sprachausgabe oder jede Audio-Adresse schicken.')}</p>
  // Timer-Karte: Gerüst und Knöpfe bleiben stehen, nur Liste und Schlummer-Zeile zählen (jede Sekunde) herunter
  patch($('#c-time'), timeHTML());
  patch($('#c-tlist'), timerListHTML());
  $$('[data-sleep="0"]').forEach(b => b.classList.toggle('hidden', !s.sleepSecs));
  const bt = s.bluetooth;
  // Bluetooth-Karte nur, wenn der Agent eingeschaltet und installiert ist (ältere Versionen ohne Dienstliste: immer)
  const agent = (s.sys.services || []).find(v => v.process === 'btagent');
  $('#c-bt').classList.toggle('hidden', !!(s.sys.services && s.sys.services.length) && !(agent && agent.enabled && !agent.missing));
    <h3>Bluetooth</h3>
    <p>${s.btMode === 'always' ? T('Always visible and ready to pair.', 'Immer sichtbar und koppelbereit.')
      : bt.open ? T('Pairing window <b>open</b>: pair now.', 'Kopplungs-Fenster <b>offen</b>: jetzt koppeln.')
        : can('buttons') ? T('Not visible. Press the Bluetooth button on the speaker or open the window here; paired phones reconnect by themselves.',
          'Nicht sichtbar. Bluetooth-Knopf am Lautsprecher drücken oder hier das Fenster öffnen; gekoppelte Handys verbinden sich selbst.')
          : T('Not visible. Open the window here or in Home Assistant; paired phones reconnect by themselves.',
            'Nicht sichtbar. Hier oder in Home Assistant das Fenster öffnen; gekoppelte Handys verbinden sich selbst.')}</p>
  bindOverview();
}
function bindOverview() {
  ['vol', 'vol2'].forEach(id => {
    const vol = $('#' + id); if (!vol) return;
    vol.oninput = () => { dragging = true; $('#' + id + '-out').textContent = vol.value; };
    vol.onchange = () => { dragging = false; vol.blur(); act(() => api('/api/volume', 'POST', { volume: +vol.value })); };
  });
  $$('[data-fav]').forEach(b => b.onclick = () => act(() => api('/api/radio/play', 'POST', { index: +b.dataset.fav })));
  bindSw($('#c-play'));
  const m = $('#mute'); if (m) m.onchange = () => act(() => api('/api/mute', 'POST', { muted: swVal('mute') }));
  const f = (id, fn) => { const e = $(id); if (e) e.onclick = fn; };
  f('#vm', () => act(() => api('/api/volume', 'POST', { delta: -5 })));
  f('#vp', () => act(() => api('/api/volume', 'POST', { delta: 5 })));
  f('#vm2', () => act(() => api('/api/volume', 'POST', { delta: -5 })));
  f('#vp2', () => act(() => api('/api/volume', 'POST', { delta: 5 })));
  f('#a-stop', () => act(() => api('/api/alarm/stop', 'POST', {})));
  f('#a-snooze', () => act(() => api('/api/alarm/snooze', 'POST', {})));
  f('#p-stop', () => act(() => api('/api/radio/stop', 'POST', {})));
  f('#bt-toggle', () => act(() => api('/api/bluetooth/pairing', 'POST', { action: 'toggle' })));
  $$('[data-quick]').forEach(b => b.onclick = () => act(() => api('/api/timers', 'POST', { seconds: b.dataset.quick * 60 }), tt('Timer started', 'Timer gestartet')));
  $$('[data-tcancel]').forEach(b => b.onclick = () => act(() => api('/api/timers/cancel', 'POST', { id: b.dataset.tcancel })));
  bindNow();
  $$('[data-sleep]').forEach(b => b.onclick = () => act(() => api('/api/sleep', 'POST', { minutes: +b.dataset.sleep }), +b.dataset.sleep ? tt('Sleep timer set', 'Schlummertimer gesetzt') : tt('Sleep timer off', 'Schlummertimer aus')));
  $$('[data-ann]').forEach(b => b.onclick = () => act(() => api('/api/announce', 'POST', { tone: b.dataset.ann })));
  f('#br-go', () => act(() => api('/api/briefing/start', 'POST', {}), tt('Briefing starts', 'Briefing beginnt')));
  f('#vo-go', () => act(() => api('/api/voice/listen', 'POST', {})));
}
function bindNow() {
  $$('[data-btc]').forEach(b => b.onclick = () => act(() => api('/api/bluetooth/control', 'POST', { action: b.dataset.btc })));
}

// Übersicht und Anzeigen, die sich laufend ändern, ohne Eingabefelder zu stören
function tickOverview() {
  const focus = document.activeElement;
  if (dragging || !$('#c-play')) return; // Seite noch nicht gezeichnet (erster Status vor dem ersten Zeichnen)
  if (focus && (focus.id === 'vol' || focus.id === 'vol2')) { // Regler behält nach dem Loslassen den Fokus: nur Wert und Anzeige nachführen, nichts neu zeichnen
    if (+focus.value !== S.volume) { focus.value = S.volume; $('#' + focus.id + '-out').textContent = S.volume; }
    return;
  }
  fillOverview(); // schreibt nur Bereiche, deren Inhalt sich geändert hat
}

