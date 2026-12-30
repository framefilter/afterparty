'use strict';
// Teile Klang, Ausgabe, Leuchtring, Klänge, Dienste, Sicherung & Update (je in PAGES)

const vizHTML = () => !S.viz.tap ? T('No music signal found yet (play something; needs the current installation).', 'Noch kein Musiksignal gefunden (etwas abspielen; braucht die aktuelle Installation).')
  : S.viz.active ? `<span class="pill" data-state="applied">${T('showing music', 'zeigt Musik')}</span>` : '';
const GROUPS = { spotify: 'Spotify Connect', upnp: 'UPnP/DLNA', cast: 'Cast', airplay: 'AirPlay', sendspin: 'Sendspin (Music Assistant)', bluetooth: 'Bluetooth', tidal: 'Tidal Connect', snapcast: 'Snapcast (Multiroom)' };
const updHTML = () => {
  const u = S.update || {};
  return `<p class="mono small">${T('Installed', 'Installiert')}: <b class="muted">${esc(u.current || CFG.version)}</b>${u.pending ? ' · ' + T('watching the new version (10 min)', 'neue Version unter Beobachtung (10 Min.)') : ''}</p>
    ${u.rolledBack ? `<div class="callout callout-warn">${T('The last update was rolled back', 'Das letzte Update wurde zurückgenommen')}: ${esc(u.rolledBack)}</div>` : ''}
    ${u.busy || u.message ? `<p class="mono small">${esc(say(u, 'message'))}</p>` : ''}
    ${u.status ? `<p class="mono small">${T('Last result', 'Letztes Ergebnis')}: ${esc(u.status)}</p>` : ''}`;
};
// Kanal und nächtliche Installation (update_auto.go); auch in Home Assistant schaltbar
const updAutoHTML = () => {
  const s = (CFG.settings || {}).update || {};
  return `<div class="field"><span class="field-label">${T('Channel', 'Kanal')}</span>${seg('u-ch', [['stable', 'Stable', 'Stabil'], ['beta', 'Beta (test builds)', 'Beta (Testfassungen)']], s.channel || (S.update || {}).channel || 'stable')}</div>
    <div class="wide">${sw('u-auto', s.auto, 'Install updates automatically at night (quietly; never while something plays; updates that restart the stock software wait for a manual install)', 'Updates nachts automatisch installieren (leise; nie, während etwas spielt; Updates, die die Hersteller-Software neu starten, warten auf die Installation von Hand)')}</div>
    <div class="field"><label class="field-label" for="u-win">${T('Night window (local time)', 'Nachtfenster (Ortszeit)')}</label><input id="u-win" class="input" value="${esc(s.autoWindow || '02:00-05:00')}" pattern="\\d{2}:\\d{2}-\\d{2}:\\d{2}"></div>
    <div class="row"><button class="btn btn-outline btn-sm" id="u-save">${T('Save', 'Speichern')}</button></div>`;
};
// ---- Ausgabe: Soundkarten und Bluetooth-Lautsprecher (output.go, btagent sink.go) ----
let outData = null;
const outName = o => o.kind === 'default' ? T('Built-in output', 'Eingebaute Ausgabe') : esc(o.name);
function outputBody() {
  const d = outData;
  let h = head('Output', 'Ausgabe', ['Where the sound comes out: the built-in output, another sound card of the hardware or a Bluetooth speaker. Switching restarts the receivers (Spotify, AirPlay …) for a moment.', 'Wo der Ton herauskommt: die eingebaute Ausgabe, eine andere Soundkarte der Hardware oder ein Bluetooth-Lautsprecher. Beim Wechsel starten die Empfänger (Spotify, AirPlay …) kurz neu.']);
  if (!d) return h + `<p>${T('Loading …', 'Lädt …')}</p>`;
  h += `<div class="list">${d.outputs.map(o => `<div class="item"><div><div class="t">${outName(o)}${o.current ? ` <span class="pill" data-state="applied">${T('in use', 'aktiv')}</span>` : ''}${o.kind === 'bluetooth' && !o.available ? ` <span class="pill" data-state="off">${T('not connected', 'nicht verbunden')}</span>` : ''}</div>
      <div class="s">${o.kind === 'default' ? T('as set up for this device', 'wie für dieses Gerät eingerichtet') : o.kind === 'card' ? T('sound card', 'Soundkarte') + ' ' + esc(o.id.slice(5)) : 'Bluetooth ' + esc(o.id.slice(3))}</div></div>
      ${o.current ? '' : `<div class="row"><button class="btn btn-outline btn-sm" data-outset="${esc(o.id)}">${T('Use', 'Verwenden')}</button></div>`}</div>`).join('')}</div>`;
  const bt = d.bluetooth;
  const bth = ['Switch the speaker on and put it into pairing mode, then search. The speaker is paired and connected with one click; afterwards it appears above and reconnects by itself.', 'Lautsprecher einschalten und in den Kopplungsmodus bringen, dann suchen. Mit einem Klick wird er gekoppelt und verbunden; danach erscheint er oben und verbindet sich von selbst wieder.'];
  h += `<h4>${T('Bluetooth speakers', 'Bluetooth-Lautsprecher')}`;
  if (!bt.available) return h + `</h4><p class="small">${T('Not available: the Bluetooth agent is off or not installed (System > Services).', 'Nicht verfügbar: Der Bluetooth-Agent ist aus oder nicht installiert (System > Dienste).')}</p>`;
  h += `${hp(bth, tt('Bluetooth speakers', 'Bluetooth-Lautsprecher'))}</h4><div class="list">${bt.devices.map(x => `<div class="item"><div><div class="t">${esc(x.name)} ${x.connected ? `<span class="pill" data-state="applied">${T('connected', 'verbunden')}</span>` : x.paired ? `<span class="pill" data-state="off">${T('paired', 'gekoppelt')}</span>` : ''}${bt.busy === x.addr ? ' …' : ''}</div><div class="s mono">${esc(x.addr)}${x.rssi ? ' · ' + x.rssi + ' dBm' : ''}</div></div>
      <div class="row">${x.connected ? `<button class="btn btn-outline btn-sm" data-btact="disconnect" data-addr="${esc(x.addr)}">${T('Disconnect', 'Trennen')}</button>` : `<button class="btn btn-outline btn-sm" data-btact="connect" data-addr="${esc(x.addr)}" ${bt.busy ? 'disabled' : ''}>${x.paired ? T('Connect', 'Verbinden') : T('Pair', 'Koppeln')}</button>`}
      ${x.paired ? `<button class="btn btn-outline btn-sm" data-btact="forget" data-addr="${esc(x.addr)}" title="${tt('Remove the pairing', 'Kopplung entfernen')}" aria-label="${tt('Remove the pairing', 'Kopplung entfernen')}">${ico('trash')}</button>` : ''}</div></div>`).join('') || `<p class="small">${bt.scanning ? T('Searching …', 'Suche läuft …') : T('No speakers found yet.', 'Noch keine Lautsprecher gefunden.')}</p>`}</div>
    ${bt.error ? `<div class="callout callout-warn">${esc(say(bt, 'error'))}</div>` : ''}
    <div class="row"><button class="btn btn-outline btn-sm" data-btact="${bt.scanning ? 'stop' : 'scan'}">${ico('search')}${bt.scanning ? T('Stop searching', 'Suche beenden') : T('Search (30 s)', 'Suchen (30 s)')}</button></div>`;
  return h;
}
const outputHTML = () => `<div class="card" data-tier="yellow" id="c-out">${outputBody()}</div>`;
let outBusy = false, outSet = 0; // outSet: an answer asked for before the output was switched is out of date
async function loadOutputs() {
  if (outBusy) return;
  outBusy = true;
  const n = outSet;
  try {
    const d = await api('/api/outputs', 'GET', undefined, NET_WAIT_MS);
    if (n !== outSet) return;
    outData = d;
  } catch (e) { return; } finally { outBusy = false; }
  const c = $('#c-out');
  if (c && shown('output')) redraw(c, outputBody);
}
function bindOutput() {
  const c = $('#c-out'); if (!c) return;
  redraw(c, outputBody); // from here on the card is only written when it changes
  if (!outData) loadOutputs();
  c.onclick = async ev => {
    const u = ev.target.closest('[data-outset]'), b = ev.target.closest('[data-btact]');
    if (b && b.dataset.btact === 'forget' && !await ask(tt('Remove the pairing with this Bluetooth speaker? To use it again, pair it again.', 'Kopplung mit diesem Bluetooth-Lautsprecher entfernen? Danach muss er neu gekoppelt werden.'), tt('Remove pairing', 'Kopplung entfernen'), true)) return;
    if (u) {
      if (!await ask(tt('Switch the output? The receivers (Spotify, AirPlay …) restart for a moment.', 'Ausgabe wechseln? Die Empfänger (Spotify, AirPlay …) starten kurz neu.'), tt('Switch output', 'Ausgabe wechseln'))) return;
      act(async () => { outData = await api('/api/outputs', 'PUT', { id: u.dataset.outset }); outSet++; redraw(c, outputBody); }, tt('Output switched', 'Ausgabe gewechselt'));
    } else if (b) {
      act(async () => { await api('/api/outputs/bluetooth', 'POST', { action: b.dataset.btact, addr: b.dataset.addr || '' }); setTimeout(loadOutputs, 800); });
    }
  };
}
setInterval(() => { if (shown('output') && S && !document.hidden) loadOutputs(); }, 2500);
const srcLimitsHTML = lim => `<div class="list">${CFG.sourceNames.map(n => `<div class="item"><div class="t">${srcName(n)}</div><div class="row">
      <label class="sr-only" for="q-lmax-${n}">${srcNameT(n)}: ${tt('highest volume %', 'höchste Lautstärke %')}</label><input class="input q-lmax" id="q-lmax-${n}" data-n="${n}" type="number" min="0" max="100" value="${(lim[n] || {}).max || 0}" style="width:3.9rem">
      <label class="sr-only" for="q-lst-${n}">${srcNameT(n)}: ${tt('start volume %', 'Lautstärke beim Start %')}</label><input class="input q-lst" id="q-lst-${n}" data-n="${n}" type="number" min="0" max="100" value="${(lim[n] || {}).start || 0}" style="width:3.9rem">
      <label class="sr-only" for="q-trim-${n}">${srcNameT(n)}: ${tt('quieter by dB', 'leiser um dB')}</label><input class="input q-trim" id="q-trim-${n}" data-n="${n}" type="number" min="0" max="20" value="${(lim[n] || {}).trimDB || 0}" style="width:3.9rem"></div></div>`).join('')}</div>`;
// ---- Klang: Klangfarbe, Raumkorrektur, Quellen ----
function viewSound() {
  const e = CFG.settings.eq || {}, so = CFG.settings.sources || { policy: 'last', limits: {} };
  const lim = so.limits || {};
  return `<div class="grid"><div class="card" data-tier="yellow" data-nodirty>${head('Tone', 'Klangfarbe', ['Applies to every source and takes effect at once.', 'Gilt für alle Quellen und wirkt sofort.'])}
    <div class="range field">${lab('e-bass', 'Bass (dB)', 'Bass (dB)', 'db')}<div class="range-row"><input id="e-bass" type="range" min="-12" max="12" step="1" value="${e.bass || 0}" ${rangeFill(e.bass, -12, 12)}><output class="range-out" id="e-bass-o">${e.bass || 0}</output></div></div>
    <div class="range field"><label for="e-treb">${T('Treble (dB)', 'Höhen (dB)')}</label><div class="range-row"><input id="e-treb" type="range" min="-12" max="12" step="1" value="${e.treble || 0}" ${rangeFill(e.treble, -12, 12)}><output class="range-out" id="e-treb-o">${e.treble || 0}</output></div></div>
    <div class="row">${sw('e-loud', e.loudness, 'Loudness', 'Loudness')}${hp('loudness')}</div><div class="row">${sw('e-night', e.night, 'Night mode', 'Nachtmodus')}${hp('night')}</div>
    <div class="row"><button class="btn btn-outline btn-sm" id="e-prev">${ico('play')}${T('Listen (quiet, 6 s)', 'Hörprobe (leise, 6 s)')}</button></div></div>
  ${roomHTML()}
  <div class="card" data-tier="cyan">${head('Sources and volume', 'Quellen und Lautstärke', 'trim')}
    <div class="field"><span class="field-label">${T('When a second source starts', 'Wenn eine zweite Quelle beginnt')}</span>${seg('q-pol', [['last', 'The newest plays, the others pause', 'Die neueste spielt, die anderen pausieren'], ['mix', 'All play together', 'Alle spielen zusammen']], so.policy)}</div>
    <div class="alarm">${fld('q-max', 'Highest volume % (0 = no limit)', 'Höchste Lautstärke % (0 = keine Grenze)', so.max || 0, 'type="number" min="0" max="100"')}
      ${fld('q-duck', 'Lower music during announcements (dB)', 'Musik bei Durchsagen absenken (dB)', so.duckDB || 0, 'type="number" min="0" max="40"', 'duck')}</div>
    <details class="more"><summary>${T('Limits per source', 'Grenzen je Quelle')}</summary>
    <div class="lab"><span class="small muted">${T('max % · start % · −dB', 'max % · Start % · −dB')}</span>${hp(['Per source: highest volume, the volume it starts with (0 = no rule) and how much quieter it plays. When a source takes over, the others fade out instead of stopping hard.', 'Je Quelle: höchste Lautstärke, Lautstärke beim Start (0 = keine Regel) und wie viel leiser sie spielt. Übernimmt eine Quelle, blenden die anderen aus, statt hart zu verstummen.'], tt('Limits per source', 'Grenzen je Quelle'))}</div>
    <div class="item" aria-hidden="true"><div class="t small mono muted">${T('Source', 'Quelle')}</div><div class="row small mono muted"><span style="width:3.9rem">${T('max %', 'max %')}</span><span style="width:3.9rem">${T('start %', 'Start %')}</span><span style="width:3.9rem">−dB</span></div></div>
    ${srcLimitsHTML(lim)}</details>
    <div class="row">${saveBtn('q-save')}</div></div></div>`;
}
// ---- Ausgabe ----
function viewOutput() {
  const d = CFG.device;
  return `<div class="grid"><div class="card" data-tier="yellow"><h3>${T('Speaker', 'Lautsprecher')}</h3>
    ${fld('s-name', 'Name (Spotify, UPnP, Cast, AirPlay, Bluetooth)', 'Name (Spotify, UPnP, Cast, AirPlay, Bluetooth)', d.name, '', 'devname')}
    <div class="field"><span class="field-label">${T('Bluetooth pairing', 'Bluetooth-Kopplung')}</span>${seg('s-bt', [['button', can('buttons') ? 'Only after button press' : 'Only after opening (here or Home Assistant)', can('buttons') ? 'Nur nach Knopfdruck' : 'Nur nach Öffnen (hier oder Home Assistant)'], ['always', 'Always open', 'Immer offen']], d.bluetoothPairing)}</div>
    ${startSoundHTML(d)}
    <div class="row">${saveBtn('s-save')}</div></div>
  ${btPairHTML()}${outputHTML()}</div>`;
}
// Startklang der Hersteller-Software (nur wo es ihn gibt); eigener Klang nur, wenn unter Klänge einer hochgeladen ist
function startSoundHTML(d) {
  if (!d.startSound) return '';
  const opts = [['chime', 'Chime', 'Gong'], ['original', 'Original', 'Original'], ['off', 'Off', 'Aus']];
  if (d.startSoundOwn || d.startSound === 'own') opts.push(['own', 'Own sound', 'Eigener Klang']);
  return `<div class="field">${lab('s-start', 'Start-up sound', 'Startklang', ['Played when the speaker is switched on. Chime: a short sound of the stock software. Original: the spoken warning of the rooted firmware ("This firmware is intended only for developers and is unsafe for normal use"). Off: silent. Own sound: the one uploaded under Sounds. After a restart the firmware causes itself, the start stays silent anyway (quiet start).', 'Erklingt beim Einschalten. Gong: ein kurzer Klang der Hersteller-Software. Original: die gesprochene Warnung der gerooteten Firmware („This firmware is intended only for developers and is unsafe for normal use“). Aus: still. Eigener Klang: der unter Klänge hochgeladene. Nach einem Neustart, den die Firmware selbst auslöst, bleibt der Start ohnehin still (leiser Start).'])}${seg('s-start', opts, d.startSound)}</div>`;
}
// ---- Leuchtring ----
function viewRing() {
  const v = CFG.settings.viz;
  return `<div class="grid"><div class="card" data-tier="cyan">${head('Light ring', 'Leuchtring', ['The ring can follow the music of all receivers or glow as a lamp. Volume knob, mute, alarm, timer and buttons keep showing their own animations.', 'Der Ring kann der Musik aller Empfänger folgen oder als Lampe leuchten. Drehrad, Stumm, Wecker, Timer und Tasten zeigen weiter ihre eigenen Animationen.'])}
    <p class="small" id="v-st">${vizHTML()}</p>
    <div class="field"><span class="field-label">${T('Display', 'Anzeige')}</span>${seg('v-mode', [['off', 'Off', 'Aus'], ['spectrum', 'Spectrum', 'Spektrum'], ['level', 'Level', 'Pegel'], ['pulse', 'Pulse', 'Puls'], ['static', 'Lamp', 'Lampe']], v.mode)}</div>
    <div class="field"><span class="field-label">${T('Colour', 'Farbe')}</span>${seg('v-col', [['rainbow', 'Rainbow', 'Regenbogen'], ['white', 'White', 'Weiß'], ['warm', 'Warm', 'Warm'], ['blue', 'Blue', 'Blau'], ['green', 'Green', 'Grün'], ['red', 'Red', 'Rot'], ['purple', 'Purple', 'Lila'], ['custom', 'Own', 'Eigene']], v.color)}</div>
    <div class="alarm"><div class="field"><label for="v-rgb">${T('Own colour', 'Eigene Farbe')}</label><input class="input" id="v-rgb" type="color" value="${'#' + ((v.rgb || []).some(x => x) ? v.rgb : [255, 190, 110]).map(x => x.toString(16).padStart(2, '0')).join('')}" style="height:2.4rem;padding:.2rem"></div>
      <div class="range field"><label for="v-bri">${T('Brightness %', 'Helligkeit %')}</label>
        <div class="range-row"><input id="v-bri" type="range" min="5" max="100" step="5" value="${v.brightness}" ${rangeFill(v.brightness, 5, 100)}><output class="range-out" id="v-bri-o">${v.brightness}</output></div></div>
      <div class="field wide"><span class="field-label">${T('Start LED (click where the display should begin)', 'Start-LED (dort klicken, wo die Anzeige beginnen soll)')}</span>
        <div class="ring-pick" role="radiogroup" aria-label="${tt('Start LED', 'Start-LED')}">${Array.from({ length: 12 }, (_, i) => `<button type="button" role="radio" data-led="${i}" style="--i:${i}" aria-checked="${+v.rotate === i}" tabindex="${(+v.rotate || 0) === i ? 0 : -1}" aria-label="LED ${i}"></button>`).join('')}<span class="ring-pick-n" id="v-rot-o">${+v.rotate || 0}</span></div>
        <input type="hidden" id="v-rot" value="${+v.rotate || 0}"></div>
      <div class="wide">${sw('v-timer', v.timerRing, 'Show the remaining time of a timer on the ring', 'Restzeit eines Timers auf dem Ring zeigen')}</div></div>
    <div class="row">${saveBtn('v-save')}<button class="btn btn-outline btn-sm" id="l-test">${ico('test')}${T('Test ring', 'Ring testen')}</button></div></div></div>`;
}
// ---- Dienste und Kennzahlen des Geräts ----
function viewServices() {
  return `<div class="grid"><div class="card">${head('Receivers', 'Empfänger', ['Switched-off services are not started and their network ports stay closed.', 'Ausgeschaltete Dienste werden nicht gestartet, ihre Netzwerk-Ports bleiben zu.'])}
    <div class="stack">${CFG.groups.map(g => sw('g-' + g.group, g.enabled, GROUPS[g.group] || g.group, GROUPS[g.group] || g.group)).join('')}</div>
    ${CFG.groups.some(g => g.group === 'spotify') ? `<p class="small muted">${T('Spotify Connect works with some Premium accounts only: Spotify blocks this kind of player for more and more of them. If every track is skipped, yours is blocked; nothing on the speaker can change that. Play Spotify through Music Assistant or AirPlay instead.', 'Spotify Connect geht nur mit manchen Premium-Konten: Spotify sperrt diese Art Player für immer mehr davon. Wird jeder Titel übersprungen, ist deines gesperrt; am Lautsprecher lässt sich das nicht ändern. Spiel Spotify dann über Music Assistant oder AirPlay.')}</p>` : ''}</div>
  <div class="card wide-card">${head('Services', 'Dienste', ['Restarting stops a service; the supervisor starts it again within 30 seconds.', 'Neustart beendet einen Dienst; der Überwacher startet ihn binnen 30 Sekunden neu.'])}
    <div id="c-link">${linkStatusHTML()}</div>
    <div class="list" id="svc-list">${svcListHTML()}</div></div>
  <div class="card" id="logcard"><h3 id="log-t">${T('Log', 'Protokoll')}</h3><div class="log" id="logbox">${tt('Choose a service.', 'Wähle einen Dienst.')}</div></div>
  <div class="card" id="c-dev">${devHTML()}</div></div>`;
}
// ---- Sicherung & Update ----
// "Alle Einstellungen löschen": Bezeichnung und Warnung an genau einer Stelle je Sprache (Protokoll und Fehler:
// eraseLabelEn/eraseLabelDe in erase_plan.go). [englisch, deutsch]
const ERASE_TEXT = {
  label: ['Erase all settings', 'Alle Einstellungen löschen'],
  warn: ['The speaker stays on its current Afterparty firmware: nothing is reinstalled or downgraded. All settings are erased, so you set it up again afterwards: Wi-Fi, the web password, and adding it to Home Assistant again.',
    'Der Lautsprecher behält seine jetzige Afterparty-Firmware: Nichts wird neu installiert oder zurückgestuft. Alle Einstellungen werden gelöscht, du richtest ihn danach neu ein: WLAN, das Web-Passwort und das erneute Hinzufügen zu Home Assistant.'],
  what: ['Erased: Home Assistant pairing and key, web password, sign-ins and API keys, all settings of this page, own wake words and sounds, Bluetooth pairings, Spotify and other logins, certificates, SSH keys, logs, the network name and the Wi-Fi. The speaker then restarts and opens its setup network "HK Invoke_…".',
    'Gelöscht werden: Kopplung und Schlüssel von Home Assistant, Web-Passwort, Anmeldungen und API-Schlüssel, alle Einstellungen dieser Seite, eigene Aktivierungswörter und Klänge, Bluetooth-Kopplungen, Spotify- und andere Anmeldungen, Zertifikate, SSH-Schlüssel, Protokolle, der Netzwerkname und das WLAN. Danach startet der Lautsprecher neu und öffnet sein Einrichtungsnetz „HK Invoke_…“.'],
  button: ['On the speaker: hold the reset button for about 10 seconds, until the light ring turns red and runs down; any button cancels.',
    'Am Lautsprecher: die Reset-Taste etwa 10 Sekunden halten, bis der Leuchtring rot wird und abläuft; jede Taste bricht ab.'],
  kept: ['The last erase kept the Wi-Fi: the speaker is still on its network and the vendor settings with the Wi-Fi password are still on it. Try again, or ask for help with the log.',
    'Das letzte Löschen hat das WLAN behalten: Der Lautsprecher ist noch in seinem Netz, und die Herstellereinstellungen samt WLAN-Passwort sind noch auf ihm. Noch einmal versuchen oder mit dem Protokoll Hilfe holen.'],
  incomplete: ['The last erase is NOT complete: some settings may still be on the speaker, and the Wi-Fi was left as it was. Try again; if it keeps failing, download the diagnostics package for a bug report.',
    'Das letzte Löschen ist NICHT vollständig: Einige Einstellungen können noch auf dem Lautsprecher sein, das WLAN blieb unverändert. Noch einmal versuchen; scheitert es weiter, das Diagnosepaket für einen Fehlerbericht herunterladen.'],
  ask: ['Erase all settings now? Enter the current web password first.', 'Jetzt alle Einstellungen löschen? Zuerst das aktuelle Web-Passwort eingeben.'],
  done: ['Erasing. The speaker restarts in setup mode; connect to its setup network to put it into your Wi-Fi.', 'Wird gelöscht. Der Lautsprecher startet im Einrichtungsmodus neu; verbinde dich mit seinem Einrichtungsnetz, um ihn ins WLAN zu bringen.'],
};
// eraseResultHTML: Ergebnis des letzten Löschens, wenn es nicht vollständig war (auch in der Übersicht).
function eraseResultHTML(dismiss) {
  const r = S.erase || {}, k = r.result === 'incomplete' ? ERASE_TEXT.incomplete : r.result === 'wifi-kept' ? ERASE_TEXT.kept : null;
  if (!k) return '';
  return `<div class="callout callout-warn"><b>${T(...ERASE_TEXT.label)}:</b> ${T(...k)}${r.reason ? ` <span class="small mono">(${esc(r.reason)})</span>` : ''}${dismiss ? ` <button class="btn btn-outline btn-sm" id="er-ok">${T('Noted', 'Verstanden')}</button>` : ` <a href="#/system/maint">${T('Backup & update', 'Sicherung & Update')}</a>`}</div>`;
}
function eraseHTML() {
  return `<div class="card" id="c-erase">${head(...ERASE_TEXT.label, ERASE_TEXT.what)}
    ${eraseResultHTML(true)}
    <div class="callout callout-warn"><b>${T('Warning', 'Achtung')}:</b> ${T(...ERASE_TEXT.warn)}</div>
    <p class="small">${T(...ERASE_TEXT.button)}</p>
    ${fld('er-pw', 'Current web password', 'Aktuelles Web-Passwort', '', 'type="password" autocomplete="current-password"')}
    <div class="row"><button class="btn btn-danger btn-sm" id="er-go">${ico('trash')}${T(...ERASE_TEXT.label)}</button></div></div>`;
}
function bindErase() {
  const ok = $('#er-ok');
  if (ok) ok.onclick = async () => { try { await api('/api/system/erase-result', 'POST', {}); S.erase = {}; ok.closest('.callout').remove(); } catch (e) { toast(friendly(e.message), 'error'); } };
  const b = $('#er-go'); if (!b) return;
  b.onclick = async () => {
    const pw = $('#er-pw').value;
    if (!pw) { toast(tt(...ERASE_TEXT.ask), 'error'); $('#er-pw').focus(); return; }
    if (!await ask(`${tt(...ERASE_TEXT.warn)}\n\n${tt(...ERASE_TEXT.what)}`, tt(...ERASE_TEXT.label), true)) return;
    try { await api('/api/system/erase', 'POST', { password: pw }); $('#er-pw').value = ''; toast(tt(...ERASE_TEXT.done), 'ok'); $('#c-erase').innerHTML = `${head(...ERASE_TEXT.label)}<p>${T(...ERASE_TEXT.done)}</p>`; }
    catch (e) { toast(friendly(e.message), 'error'); }
  };
}
function viewMaint() {
  return `<div class="grid"><div class="card">${head('Back up and restore', 'Sichern und wiederherstellen', ['The backup holds the settings, Bluetooth pairings, Spotify login and SSH keys. It contains secrets: keep it safe.', 'Die Sicherung enthält Einstellungen, Bluetooth-Kopplungen, Spotify-Anmeldung und SSH-Schlüssel. Sie enthält Geheimnisse: sicher aufbewahren.'])}
    <div class="row"><a class="btn btn-outline btn-sm" href="/api/backup">${ico('down')}${T('Download backup', 'Sicherung herunterladen')}</a>
      <label class="btn btn-outline btn-sm">${ico('up')}${T('Restore …', 'Wiederherstellen …')}<input type="file" id="b-file" class="sr-only" accept=".gz,.tgz,application/gzip"></label></div>
    <div class="row"><a class="btn btn-outline btn-sm" href="/api/diag">${ico('down')}${T('Diagnostics package', 'Diagnosepaket')}</a>${hp(['For a bug report: status, settings and logs. Passwords, keys, your location, calendar links, the Wi-Fi name and what was said are taken out. Names of the speaker, alarms and stations, what is playing and addresses in your home network stay in.', 'Für einen Fehlerbericht: Status, Einstellungen und Protokolle. Passwörter, Schlüssel, Standort, Kalenderadressen, WLAN-Name und Gesprochenes sind entfernt. Namen von Lautsprecher, Weckern und Sendern, der laufende Titel und Adressen im Heimnetz bleiben drin.'], tt('Diagnostics package', 'Diagnosepaket'))}</div>
    <div class="row"><a class="btn btn-outline btn-sm" id="fr-open" href="#/setup">${T('Start setup assistant', 'Einrichtungsassistent starten')}</a>${hp(['Go through the first steps again: password, connection, name and room.', 'Die ersten Schritte noch einmal durchgehen: Passwort, Anbindung, Name und Raum.'], tt('Start setup assistant', 'Einrichtungsassistent starten'))}</div></div>
  <div class="card"><h3>${T('Update', 'Update')}</h3>
    <div id="u-st">${updHTML()}</div>
    ${(S.update || {}).keySet ? `${(S.update || {}).checkOff ? `<p class="small">${T('The release check is off on this speaker (UPDATE_CHECK="off"): updates come with ./install.sh or scripts/rollout.sh, or by uploading a signed package here.', 'Die Release-Prüfung ist auf diesem Lautsprecher aus (UPDATE_CHECK="off"): Updates kommen mit ./install.sh oder scripts/rollout.sh oder als hier hochgeladenes, signiertes Paket.')}</p>` : `<div class="row"><button class="btn btn-outline btn-sm" id="u-check">${T('Check', 'Prüfen')}</button><button class="btn btn-accent btn-sm hidden" id="u-inst">${T('Install', 'Installieren')}</button></div>`}
      ${(S.update || {}).checkOff ? '' : updAutoHTML()}
      <p class="small">${T('Without internet on the speaker: upload the package and its .sig file.', 'Ohne Internet am Lautsprecher: Paket und .sig-Datei hochladen.')}</p>
      <div class="row"><input type="file" id="u-pkg" accept=".gz"><input type="file" id="u-sig" accept=".sig"><button class="btn btn-outline btn-sm" id="u-up">${ico('up')}${T('Upload', 'Hochladen')}</button></div>`
      : `<p>${T('Updates from here need the release signing key (UPDATE_PUBKEY in the config file, see README). Until then update with ./install.sh.', 'Updates von hier brauchen den Signaturschlüssel der Releases (UPDATE_PUBKEY in der Datei config, siehe README). Bis dahin mit ./install.sh aktualisieren.')}</p>`}
    <div class="row"><button class="btn btn-outline btn-sm" id="u-back">${ico('restart')}${T('Roll back last update', 'Letztes Update zurücknehmen')}</button></div></div>
  ${eraseHTML()}</div>`;
}
// ---------------------------------------------------------------- Raumkorrektur
let roomCurves = [], roomNoise = null, roomSuggest = null, roomBusy = false;
const eqBody = () => { const e = CFG.settings.eq || {}; return { bass: e.bass || 0, treble: e.treble || 0, loudness: !!e.loudness, night: !!e.night, roomOn: !!e.roomOn, room: e.room || [] }; };
function roomBandsHTML(bands) {
  if (!bands.length) return `<p class="small">${T('No filters.', 'Keine Filter.')}</p>`;
  return `<div class="rb rb-head small mono muted"><span aria-hidden="true">Hz</span><span aria-hidden="true">dB</span><span><span aria-hidden="true">Q</span>${hp('q', tt('Q (width)', 'Güte (Breite)'))}</span><span></span></div>`
    + bands.map((b, i) => `<div class="rb" data-rb="${i}">
    <label class="sr-only" for="rb-hz-${i}">${tt('Filter', 'Filter')} ${i + 1}: Hz</label><input class="input rb-hz" id="rb-hz-${i}" type="number" min="20" max="20000" step="1" value="${b.hz}">
    <label class="sr-only" for="rb-db-${i}">${tt('Filter', 'Filter')} ${i + 1}: dB</label><input class="input rb-db" id="rb-db-${i}" type="number" min="-15" max="6" step="0.1" value="${b.db}">
    <label class="sr-only" for="rb-q-${i}">${tt('Filter', 'Filter')} ${i + 1}: ${tt('Q (width)', 'Güte (Breite)')}</label><input class="input rb-q" id="rb-q-${i}" type="number" min="0.3" max="10" step="0.1" value="${b.q}">
    <button class="btn btn-outline btn-sm" data-rbdel="${i}" aria-label="${tt('Delete', 'Löschen')}">${ico('trash')}</button></div>`).join('');
}
function roomHTML() {
  const e = CFG.settings.eq || {};
  const bands = draft.room || (draft.room = JSON.parse(JSON.stringify(e.room || [])));
  return `<div class="card" data-tier="yellow">${head('Room correction', 'Raumkorrektur', ['Rooms boost single bass notes (room modes): they boom. Measure with your phone at the listening place; the speaker plays pink noise and the page suggests filters that only cut.', 'Räume verstärken einzelne Basstöne (Raummoden): es dröhnt. Miss mit dem Handy am Hörplatz; der Lautsprecher spielt rosa Rauschen, die Seite schlägt Filter vor, die nur absenken.'])}
    ${window.isSecureContext ? '' : `<div class="callout callout-warn">${T('Measuring needs the microphone, and browsers allow it only over HTTPS: switch it on under System > HTTPS. Filters can still be entered by hand.', 'Messen braucht das Mikrofon, und Browser geben es nur über HTTPS frei: unter System > HTTPS einschalten. Filter lassen sich auch von Hand eintragen.')}</div>`}
    ${sw('rq-on', e.roomOn, 'Room correction on', 'Raumkorrektur an')}
    <div class="list" id="rq-bands">${roomBandsHTML(bands)}</div>
    <div class="row"><button class="btn btn-outline btn-sm" id="rq-add" ${bands.length >= 6 ? 'disabled' : ''}>${ico('plus')}${T('Add filter', 'Filter hinzufügen')}</button>
      ${saveBtn('rq-save')}</div>
    <div class="row"><button class="btn btn-outline btn-sm" id="rq-measure" ${window.isSecureContext && navigator.mediaDevices ? '' : 'disabled'}>${ico('wave')}${T('Measure position', 'Position messen')} ${roomCurves.length + 1}</button>${hp(['1. Usual listening volume. 2. Phone at ear height at your seat, room quiet. 3. Measure; 2 or 3 positions make it more reliable.', '1. Übliche Lautstärke. 2. Handy in Ohrhöhe am Sitzplatz, Raum ruhig. 3. Messen; 2 oder 3 Positionen machen es verlässlicher.'], tt('Measure position', 'Position messen'))}
      ${roomCurves.length ? `<button class="btn btn-outline btn-sm" id="rq-reset">${T('Discard measurements', 'Messungen verwerfen')}</button>` : ''}</div>
    <div id="rq-result">${roomResultHTML()}</div></div>`;
}
function chartSVG(lines) {
  const W = 600, H = 200, x = f => Math.log10(f / 20) / 3 * W, y = d => H / 2 - d * (H / 2) / 15;
  const grid = [50, 100, 200, 500, 1000, 2000, 5000, 10000].map(f => `<line class="chart-grid" x1="${x(f)}" x2="${x(f)}" y1="0" y2="${H}"/><text class="chart-label" x="${x(f) + 3}" y="${H - 4}">${f >= 1000 ? f / 1000 + 'k' : f}</text>`).join('')
    + [-10, 10].map(d => `<line class="chart-grid" x1="0" x2="${W}" y1="${y(d)}" y2="${y(d)}"/><text class="chart-label" x="3" y="${y(d) - 3}">${d > 0 ? '+' : ''}${d} dB</text>`).join('');
  const pl = (pts, cls) => `<polyline class="${cls}" points="${pts.filter(p => p.hz >= 20 && p.hz <= 20000).map(p => `${x(p.hz).toFixed(1)},${y(Math.max(-15, Math.min(15, p.db))).toFixed(1)}`).join(' ')}"/>`;
  return `<svg class="chart" viewBox="0 0 ${W} ${H}" role="img" aria-label="${tt('Frequency response', 'Frequenzgang')}"><line class="chart-zero" x1="0" x2="${W}" y1="${y(0)}" y2="${y(0)}"/>${grid}${lines.map(l => pl(l[0], l[1])).join('')}</svg>`;
}
function roomResultHTML() {
  if (!roomSuggest) return '';
  const s = roomSuggest;
  return `${chartSVG([[s.before, 'chart-before'], [s.after, 'chart-after']])}
    <p class="small"><span class="chart-key chart-before"></span>${T('measured', 'gemessen')} (${roomCurves.length} ${tt('position(s)', 'Position(en)')}) <span class="chart-key chart-after"></span>${T('with the suggested filters', 'mit den vorgeschlagenen Filtern')}</p>
    ${s.warn ? `<div class="callout callout-warn">${s.warn}</div>` : ''}
    <p class="mono small">${s.bands.length ? s.bands.map(b => `${b.hz} Hz ${b.db} dB Q ${b.q}`).join(' · ') : T('No boom found - nothing to correct.', 'Kein Dröhnen gefunden - nichts zu korrigieren.')}</p>
    ${s.bands.length ? `<div class="row"><button class="btn btn-accent btn-sm" id="rq-apply">${T('Use these filters', 'Diese Filter übernehmen')}</button></div>` : ''}`;
}
function collectRoom() {
  draft.room = $$('#rq-bands [data-rb]').map(el => ({ hz: +$('.rb-hz', el).value || 100, db: +$('.rb-db', el).value || 0, q: +$('.rb-q', el).value || 1 }));
  return draft.room;
}
// Mikrofon aufnehmen: mittlere Leistung je FFT-Bin über secs Sekunden
let roomLeft = false; // page left while measuring
const roomHere = () => { if (roomLeft) throw new Error('left'); };
async function capturePower(an, secs) {
  const n = an.frequencyBinCount, acc = new Float64Array(n), buf = new Float32Array(n);
  let k = 0;
  const end = performance.now() + secs * 1000;
  while (performance.now() < end) {
    await new Promise(r => setTimeout(r, 120));
    roomHere();
    an.getFloatFrequencyData(buf);
    for (let i = 0; i < n; i++) acc[i] += Math.pow(10, buf[i] / 10);
    k++;
  }
  for (let i = 0; i < n; i++) acc[i] /= Math.max(1, k);
  return acc;
}
async function measureRoom() {
  if (roomBusy) return;
  roomBusy = true; roomLeft = false;
  const btn = $('#rq-measure'), say = m => { if (btn) btn.textContent = m; };
  let stream = null, ctx = null;
  try {
    stream = await navigator.mediaDevices.getUserMedia({ audio: { echoCancellation: false, noiseSuppression: false, autoGainControl: false } });
    roomHere();
    ctx = new (window.AudioContext || window.webkitAudioContext)();
    const an = ctx.createAnalyser(); an.fftSize = 32768; an.smoothingTimeConstant = 0;
    ctx.createMediaStreamSource(stream).connect(an);
    const binHz = ctx.sampleRate / an.fftSize;
    say(tt('Quiet please …', 'Bitte Ruhe …'));
    const noise = RoomEQ.smooth(binHz, await capturePower(an, 2));
    await api('/api/measure/start', 'POST', { seconds: 12 });
    say(tt('Measuring …', 'Misst …'));
    await new Promise(r => setTimeout(r, 1500));
    const curve = RoomEQ.smooth(binHz, await capturePower(an, 8));
    await api('/api/measure/stop', 'POST', {});
    const snr = RoomEQ.snr(curve, noise);
    roomCurves.push(curve); roomNoise = noise;
    roomSuggest = RoomEQ.suggest(RoomEQ.average(roomCurves));
    roomSuggest.warn = snr < 10 ? tt(`Only ${snr.toFixed(0)} dB above the room noise: turn the speaker up and measure again.`, `Nur ${snr.toFixed(0)} dB über dem Raumgeräusch: lauter stellen und neu messen.`) : '';
  } catch (e) {
    api('/api/measure/stop', 'POST', {}).catch(() => {});
    if (!roomLeft) toast(e.message || String(e), 'error');
  } finally {
    if (stream) stream.getTracks().forEach(t => t.stop());
    if (ctx) ctx.close();
    roomBusy = false;
    collectRoomSafe(); render('sound');
  }
}
const collectRoomSafe = () => { if ($('#rq-bands')) collectRoom(); };
function bindRoom() {
  const saveRoom = async () => { collectRoom(); await api('/api/settings/eq', 'PUT', { ...eqBody(), roomOn: swVal('rq-on'), room: draft.room }); delete draft.room; await loadCfg(); };
  $('#rq-add').onclick = () => { collectRoom(); draft.room.push({ hz: 100, db: -3, q: 4 }); dirty = true; render('sound'); };
  $$('[data-rbdel]').forEach(b => b.onclick = () => { collectRoom(); removeWithUndo(draft.room, +b.dataset.rbdel, tt('Filter', 'Filter'), 'rq-save'); });
  saver('rq-save', saveRoom);
  $('#rq-measure').onclick = () => measureRoom();
  const r = $('#rq-reset'); if (r) r.onclick = () => { roomCurves = []; roomSuggest = null; render('sound'); };
  const ap = $('#rq-apply'); if (ap) ap.onclick = () => act(async () => { draft.room = roomSuggest.bands.slice(0, 6); $('#rq-bands').innerHTML = roomBandsHTML(draft.room); $('#rq-on').setAttribute('aria-checked', 'true'); await saveRoom(); }, tt('Room correction on', 'Raumkorrektur an'));
}

// ---------------------------------------------------------------- Klänge
let soundsData = null, soundsBusy = false, soundsMore = false; // soundsMore: leftover files unfolded, also after a redraw
// when the speaker plays a sound, in the order of the list; the first four are files of the stock software
const SOUND_ROLES = { start: ['Start-up', 'Einschalten'], bt_pairing: ['Bluetooth pairing', 'Bluetooth-Kopplung'], bt_connected: ['Bluetooth connected', 'Bluetooth verbunden'], bt_cancelled: ['Bluetooth pairing cancelled', 'Bluetooth-Kopplung abgebrochen'] };
const TONES = { wake: ['Wake word heard', 'Aktivierungswort gehört'], alarm: ['Alarm', 'Wecker'], timer: ['Timer', 'Timer'], chime: ['Chime (also briefing)', 'Gong (auch Briefing)'], bell: ['Door bell', 'Türklingel'], beep: ['Beep', 'Piep'] };
function soundRowHTML(target, title, sub, replaced, back = ['Original', 'Original']) {
  const t = esc(target);
  return `<div class="item"><div><div class="t">${title}${replaced ? ` <span class="pill" data-state="applied">${T('own', 'eigener')}</span>` : ''}</div><div class="s">${sub}</div></div>
    <div class="row"><button class="btn btn-outline btn-sm" data-snplay="${t}" aria-label="${tt('Play on the speaker', 'Auf dem Lautsprecher abspielen')}" title="${tt('Play on the speaker', 'Auf dem Lautsprecher abspielen')}">${ico('play')}</button>
      <label class="btn btn-outline btn-sm" title="${tt('Replace with a file (WAV, MP3, OGG, FLAC)', 'Durch eine Datei ersetzen (WAV, MP3, OGG, FLAC)')}">${ico('up')}${T('Replace', 'Ersetzen')}<input type="file" accept="audio/*,.wav,.mp3,.ogg,.flac" data-snup="${t}" class="sr-only"></label>
      ${replaced ? `<button class="btn btn-outline btn-sm" data-snreset="${t}">${T(...back)}</button>` : ''}</div></div>`;
}
const vendorSub = v => `${v.seconds} s${v.replaced && !v.mounted ? ' · ' + tt('not mounted yet', 'noch nicht eingehängt') : ''}`;
const vendorFormat = v => `${esc(v.path)} · ${v.format.rate} Hz · ${v.format.channels === 1 ? tt('mono', 'mono') : tt('stereo', 'stereo')} · `;
function soundsHTML() {
  const d = soundsData;
  const help = ['The sounds this speaker plays. Replace any of them with your own file (WAV, MP3, OGG or FLAC); it is converted as needed. The button next to it brings the built-in one back.', 'Die Klänge, die dieser Lautsprecher spielt. Jeden davon kannst du durch eine eigene Datei ersetzen (WAV, MP3, OGG oder FLAC); sie wird passend umgewandelt. Der Knopf daneben holt den eingebauten zurück.'];
  if (!d) return `<div class="grid"><div class="card wide-card">${head('Sounds', 'Klänge', help)}<p>${T('Loading …', 'Lädt …')}</p></div></div>`;
  const byRole = Object.fromEntries(d.vendor.filter(v => v.role).map(v => [v.role, v])), rest = d.vendor.filter(v => !v.role);
  const wakeOn = !(CFG.settings.voice || {}).wakeSilent;
  const byTone = Object.fromEntries(d.tones.map(x => [x.id, x]));
  const rows = [
    ...Object.keys(SOUND_ROLES).filter(r => byRole[r]).map(r => soundRowHTML('vendor:' + byRole[r].path, T(...SOUND_ROLES[r]), vendorSub(byRole[r]), byRole[r].replaced, r === 'start' ? ['Chime', 'Gong'] : undefined)),
    ...Object.keys(TONES).filter(t => byTone[t]).map(t => soundRowHTML('tone:' + t, T(...TONES[t]), t === 'wake' && !wakeOn ? T('off', 'aus') : byTone[t].replaced ? `${byTone[t].seconds} s` : T('built in', 'eingebaut'), byTone[t].replaced)),
  ];
  return `<div class="grid"><div class="card wide-card">${head('Sounds', 'Klänge', help)}
    <div class="list" id="sn-list">${rows.join('')}</div>
    <div class="row">${sw('sn-wake', wakeOn, 'Play a sound after the wake word', 'Klang nach dem Aktivierungswort')}${hp(['Your own sound for this can be at most 2 seconds long: the speaker is already listening while it plays.', 'Ein eigener Klang dafür darf höchstens 2 Sekunden lang sein: Der Lautsprecher hört schon zu, während er spielt.'], tt('Sound after the wake word', 'Klang nach dem Aktivierungswort'))}</div>
    ${can('vendorSounds') ? `<details class="more" id="sn-more"${soundsMore ? ' open' : ''}><summary>${T('Other sound files on the speaker', 'Weitere Klangdateien auf dem Lautsprecher')}</summary>
    <p class="small">${T('Left over from the original software. As far as we know the speaker never plays them.', 'Reste der ursprünglichen Software. Soweit bekannt spielt der Lautsprecher sie nie.')}</p>
    <div class="list" id="sn-vendor">${rest.map(v => soundRowHTML('vendor:' + v.path, esc(v.name), vendorFormat(v) + vendorSub(v), v.replaced)).join('') || `<p class="small">${T('No WAV sounds found.', 'Keine WAV-Klänge gefunden.')}</p>`}</div>
    <div class="row"><button class="btn btn-outline btn-sm" id="sn-scan">${ico('search')}${T('Search again', 'Neu suchen')}</button></div></details>` : ''}</div></div>`;
}
async function loadSounds(rescan) {
  try { soundsData = await api('/api/sounds' + (rescan ? '?rescan=1' : '')); } catch (e) { toast(e.message, 'error'); return; }
  if (!inFormFocus()) render('sounds');
}
function bindSounds() {
  if (!soundsData) loadSounds(false);
  $$('[data-snplay]').forEach(b => b.onclick = () => act(() => api('/api/sounds/play', 'POST', { target: b.dataset.snplay })));
  $$('[data-snreset]').forEach(b => b.onclick = async () => (await ask(tt('Go back to the built-in sound? Your own sound for it is removed.', 'Zum eingebauten Klang zurück? Dein eigener Klang dafür wird entfernt.'), tt('Use original', 'Original verwenden'), true)) && act(async () => { await api('/api/sounds/reset', 'POST', { target: b.dataset.snreset }); await loadSounds(false); }, tt('Original restored', 'Original wiederhergestellt')));
  $$('[data-snup]').forEach(inp => inp.onchange = async () => {
    const f = inp.files[0];
    inp.value = ''; inp.blur(); // the same file can be chosen again; a focused field would hold back the redraw
    if (!f || soundsBusy) return;
    soundsBusy = true;
    try {
      await api('/api/sounds/upload?target=' + encodeURIComponent(inp.dataset.snup), 'POST', f, 0, f.type || 'application/octet-stream');
      toast(tt('Replaced', 'Ersetzt'), 'ok'); await loadSounds(false);
    } catch (e) { toast(e.message, 'error'); }
    soundsBusy = false;
  });
  if ($('#sn-wake')) bindSw($('#sn-wake').parentElement); // render(part) does not
  if ($('#sn-wake')) $('#sn-wake').addEventListener('change', () => act(async () => { await api('/api/sounds/wake', 'POST', { on: swVal('sn-wake') }); await loadCfg(); render('sounds'); }));
  if ($('#sn-more')) $('#sn-more').addEventListener('toggle', () => { soundsMore = $('#sn-more').open; });
  if ($('#sn-scan')) $('#sn-scan').onclick = () => act(() => loadSounds(true));
}

function svcListHTML() {
  const st = Object.fromEntries((S.sys.services || []).map(v => [v.name, v]));
  return [...CFG.services.map(d => d.name), 'hook'].map(n => {
    const v = st[n] || {};
    const label = n === 'hook' ? T('Supervisor (hook)', 'Überwacher (Hook)') : (v.title ? sayT(v, 'title') : esc(n));
    const state = n === 'hook' ? '' : !v.enabled ? T('off', 'aus') : v.missing ? T(`not installed (needs ${v.requires})`, `nicht installiert (braucht ${v.requires})`) : v.failing ? T(`keeps failing (${v.fails}×), retry in ${v.waitSecs} s`, `fällt aus (${v.fails}×), neuer Versuch in ${v.waitSecs} s`) : v.running ? T('running', 'läuft') + (v.restarts ? ` · ${v.restarts}× ${tt('restarted', 'neu gestartet')}` : '') : T('not running', 'läuft nicht');
    return `<div class="item"><div><div class="t">${label}</div><div class="s">${n}${state ? ' · ' : ''}${state}</div></div><div class="row"><button class="btn btn-outline btn-sm" data-log="${n}">${T('Log', 'Protokoll')}</button>${n === 'hook' || !v.running ? '' : `<button class="btn btn-outline btn-sm" data-rs="${n}" aria-label="${tt('Restart', 'Neu starten')}">${ico('restart')}</button>`}</div></div>`;
  }).join('');
}
function bindSvcList() {
  $$('[data-rs]').forEach(b => b.onclick = () => act(() => api('/api/services/restart', 'POST', { name: b.dataset.rs }), tt('Stopped, will restart within 30 s', 'Gestoppt, startet binnen 30 s neu')));
  $$('[data-log]').forEach(b => b.onclick = async () => {
    try { const r = await api('/api/logs?name=' + b.dataset.log); $('#logbox').textContent = r.log || '–'; $('#logbox').scrollTop = 1e9; } catch (e) { toast(e.message, 'error'); }
  });
}
// Klang wirkt sofort; der vorige Stand lässt sich zurückholen
let eqTimer = null, eqBefore = null;
function eqLive() {
  if (!eqBefore) eqBefore = eqBody();
  clearTimeout(eqTimer);
  // read now: the fields are gone when the page is left before the timer ends
  const body = { ...eqBody(), bass: +$('#e-bass').value, treble: +$('#e-treb').value, loudness: swVal('e-loud'), night: swVal('e-night') };
  eqTimer = setTimeout(async () => {
    const before = eqBefore; eqBefore = null;
    try {
      await api('/api/settings/eq', 'PUT', body);
      await loadCfg();
      toast(tt('Sound applied', 'Klang übernommen'), 'ok', { label: tt('Undo', 'Rückgängig'), fn: () => act(async () => { await api('/api/settings/eq', 'PUT', before); await loadCfg(); render('sound'); }) });
    } catch (e) { toast(friendly(e.message), 'error'); }
  }, 350);
}
const rng = (id) => { const el = $('#' + id); if (el) el.oninput = () => { $('#' + id + '-o').textContent = el.value; }; };
function bindSound() {
  bindSw($('#view')); bindSeg($('#view'));
  rng('e-bass'); rng('e-treb');
    ['e-bass', 'e-treb'].forEach(id => $('#' + id).addEventListener('change', eqLive));
    ['e-loud', 'e-night'].forEach(id => $('#' + id).addEventListener('change', eqLive));
    $('#e-prev').onclick = () => act(() => api('/api/eq/preview', 'POST', {}), tt('Playing a short sample', 'Spielt eine kurze Hörprobe'));
    saver('q-save', async () => {
      const limits = {};
      CFG.sourceNames.forEach(n => { limits[n] = { max: +$(`.q-lmax[data-n="${n}"]`).value || 0, start: +$(`.q-lst[data-n="${n}"]`).value || 0, trimDB: +$(`.q-trim[data-n="${n}"]`).value || 0 }; });
      await api('/api/settings/sources', 'PUT', { policy: segVal('q-pol'), max: +$('#q-max').value || 0, duckDB: +$('#q-duck').value || 0, limits }); await loadCfg();
    });
    bindRoom();
}
function bindOutputPart() {
  bindSw($('#view')); bindSeg($('#view'));
  bindOutput(); bindBtPair();
    saver('s-save', async () => {
      const name = $('#s-name').value, old = CFG.device.name;
      const body = { name, bluetoothPairing: segVal('s-bt') };
      if ($('#s-start')) body.startSound = segVal('s-start');
      await api('/api/settings/device', 'PUT', body); await loadCfg();
      if (name !== old) needsRestart(['DEVICE_NAME']);
    });
}
function bindRing() {
  bindSw($('#view')); bindSeg($('#view'));
    $('#l-test').onclick = () => act(() => api('/api/led/test', 'POST', {}));
    rng('v-bri');
    $('#v-rgb').oninput = () => $$('#v-col button').forEach(x => x.setAttribute('aria-pressed', x.dataset.v === 'custom'));
    const leds = $$('.ring-pick [data-led]');
    leds.forEach((b, i) => {
      b.onclick = () => { leds.forEach(x => { x.setAttribute('aria-checked', x === b); x.tabIndex = x === b ? 0 : -1; }); $('#v-rot').value = b.dataset.led; $('#v-rot-o').textContent = b.dataset.led; };
      b.onkeydown = e => {
        const by = { ArrowRight: 1, ArrowDown: 1, ArrowLeft: -1, ArrowUp: -1 }[e.key]; if (!by) return;
        e.preventDefault();
        const n = leds[(i + by + leds.length) % leds.length]; n.focus(); n.click();
      };
    });
    saver('v-save', async () => {
      const h = $('#v-rgb').value, rgb = [1, 3, 5].map(i => parseInt(h.slice(i, i + 2), 16));
      await api('/api/settings/viz', 'PUT', { mode: segVal('v-mode'), color: segVal('v-col'), rgb, brightness: +$('#v-bri').value, rotate: +$('#v-rot').value || 0, timerRing: swVal('v-timer') }); await loadCfg();
    });
}
function bindServices() {
  bindSw($('#view'));
    CFG.groups.forEach(g => { const el = $('#g-' + g.group); el.onchange = () => act(async () => { await api('/api/services/group', 'POST', { group: g.group, enabled: swVal('g-' + g.group) }); await loadCfg(); }, swVal('g-' + g.group) ? tt('Switched on, starts in a few seconds', 'Eingeschaltet, startet in wenigen Sekunden') : tt('Switched off', 'Ausgeschaltet')); });
    bindSvcList();
}
function bindMaint() {
  bindSw($('#view')); bindSeg($('#view')); bindErase();
    $('#b-file').onchange = async () => {
      const inp = $('#b-file'), f = inp.files[0]; if (!f) return;
      inp.value = ''; inp.blur(); // the same file can be chosen again, e.g. after a wrong password
      const pw = await askPw(tt('Restore this backup? Settings, pairings and keys are replaced and all services restart.', 'Diese Sicherung zurückspielen? Einstellungen, Kopplungen und Schlüssel werden ersetzt, alle Dienste starten neu.'), tt('Restore backup', 'Sicherung zurückspielen'), true); if (!pw) return;
      try { await api('/api/restore', 'POST', f, 0, 'application/gzip', { 'X-Confirm-Password': encodeURIComponent(pw) }); toast(tt('Restored, services restart', 'Wiederhergestellt, Dienste starten neu'), 'ok'); }
      catch (e) { toast(friendly(e.message), 'error'); }
    };
    const uc = $('#u-check');
    if (uc) uc.onclick = () => act(async () => {
      const r = await api('/api/update');
      $('#u-st').innerHTML = updHTML() + `<p class="mono small">${r.message ? esc(say(r, 'message')) : r.keyMismatch ? T(`Version ${esc(r.latest)} is published, but its packages are not signed with this speaker's update key (UPDATE_PUBKEY), so it cannot be installed here. Update with ./install.sh, or set a release source whose packages carry this key.`, `Version ${esc(r.latest)} ist erschienen, ihre Pakete sind aber nicht mit dem Update-Schlüssel dieses Lautsprechers (UPDATE_PUBKEY) signiert und lassen sich hier nicht installieren. Mit ./install.sh aktualisieren oder eine Release-Quelle wählen, deren Pakete diesen Schlüssel tragen.`) : r.available ? T('New version', 'Neue Version') + ': <b>' + esc(r.latest) + '</b>' : T('Up to date', 'Aktuell') + (r.latest ? ' (' + esc(r.latest) + ')' : '')}</p>${r.notes ? `<div class="log">${esc(r.notes)}</div>` : ''}`;
      $('#u-inst').classList.toggle('hidden', !r.available);
    });
    if ($('#u-save')) saver('u-save', async () => {
      const cur = (CFG.settings || {}).update || {}, v = segVal('u-ch');
      const ch = !cur.channel && v === ((S.update || {}).channel || 'stable') ? '' : v; // not chosen here: stays with the running version
      await api('/api/settings/update', 'PUT', { ...cur, channel: ch, auto: swVal('u-auto'), autoWindow: $('#u-win').value.trim() }); await loadCfg();
    });
    const ui = $('#u-inst');
    if (ui) ui.onclick = async () => { if (await ask(tt('Install the update now? All services restart; a failing update is rolled back automatically.', 'Update jetzt installieren? Alle Dienste starten neu; ein fehlerhaftes Update wird von selbst zurückgenommen.'), tt('Install update', 'Update installieren'))) act(() => api('/api/update/install', 'POST', {}), tt('Update is being installed', 'Update wird installiert')); };
    const uu = $('#u-up');
    if (uu) uu.onclick = async () => {
      const p = $('#u-pkg').files[0], g = $('#u-sig').files[0];
      if (!p || !g) { toast(tt('Choose package and .sig file', 'Paket und .sig-Datei wählen'), 'error'); return; }
      const fd = new FormData(); fd.append('file', p); fd.append('sig', await g.text());
      try { await api('/api/update/upload', 'POST', fd, 0, true); toast(tt('Update is being installed', 'Update wird installiert'), 'ok'); }
      catch (e) { toast(friendly(e.message), 'error'); }
    };
    $('#u-back').onclick = async () => { if (await ask(tt('Go back to the version before the last update? All services restart.', 'Zum Stand vor dem letzten Update zurückkehren? Alle Dienste starten neu.'), tt('Roll back', 'Zurücknehmen'), true)) act(() => api('/api/update/rollback', 'POST', {}), tt('Rolling back, services restart', 'Wird zurückgenommen, Dienste starten neu')); };
}

PAGES.sound = { view: viewSound, bind: bindSound, leave: () => { roomLeft = true; } };
PAGES.output = { view: viewOutput, bind: bindOutputPart, tick: () => { const c = $('#c-bt'); if (c) patch(c, btHTML()); } };
PAGES.ring = { view: viewRing, bind: bindRing, tick: () => patch($('#v-st'), vizHTML()) };
PAGES.sounds = { view: soundsHTML, bind: bindSounds };
PAGES.services = { view: viewServices, bind: bindServices, tick: () => { if (patch($('#svc-list'), svcListHTML())) bindSvcList(); patch($('#c-link'), linkStatusHTML()); patch($('#c-dev'), devHTML()); } };
PAGES.maint = { view: viewMaint, bind: bindMaint, tick: () => { if (!$('#u-inst:not(.hidden)')) patch($('#u-st'), updHTML()); } };
