'use strict';
// Bereich „Home Assistant“

// der Knopf wechselt zwischen „mit“ und „ohne“; solange Home Assistant verbunden ist, fehlt er
const linkBtn = off => off ? `<button type="button" class="btn btn-accent btn-sm" data-link="esphome">${T('Use with Home Assistant', 'Mit Home Assistant nutzen')}</button>`
  : `<button type="button" class="btn btn-quiet btn-sm" data-link="none">${T('Use without Home Assistant', 'Ohne Home Assistant nutzen')}</button>`;
// Zustand der Anbindung; ein neuer Lautsprecher sagt, wo man ihn hinzufügt
const espHTML = () => {
  const e = S.esphome || {};
  if (e.connected) return `<p>${T('Connected to Home Assistant.', 'Mit Home Assistant verbunden.')}</p>`;
  if (e.error) return `<div class="callout callout-warn"><b>${T('The connection for Home Assistant is not running', 'Die Verbindung für Home Assistant läuft nicht')}</b>: ${esc(say(e, 'error'))}</div>`;
  if (e.on && e.paired) return `<p>${T('Added to Home Assistant. Waiting for it to connect.', 'In Home Assistant hinzugefügt. Wartet auf die Verbindung.')}</p>${linkBtn(false)}`;
  if (e.on) return `<p>${T('Ready to add: in Home Assistant, open Settings > Devices & services. The speaker is listed there as discovered. Click Add.', 'Bereit zum Hinzufügen: in Home Assistant Einstellungen > Geräte & Dienste öffnen. Der Lautsprecher steht dort unter den entdeckten Geräten. Auf Hinzufügen klicken.')}</p>${linkBtn(false)}`;
  if (e.off) return `<p>${T('This speaker is used without Home Assistant.', 'Dieser Lautsprecher wird ohne Home Assistant benutzt.')}</p>${linkBtn(true)}`;
  return `<p>${T('Starting …', 'Startet …')}</p>`;
};
const linkCardHTML = () => `<div class="card" data-tier="yellow">${head('Connection', 'Anbindung', 'halink')}
    <div id="esp-st">${espHTML()}</div></div>`;
const managedHTML = () => `<div class="card" id="ha-managed"><h3>${T('Managed in Home Assistant', 'In Home Assistant verwaltet')}</h3>
    <p class="small">${T('Volume, wake words, timers and announcements come from the ESPHome device in Home Assistant. Changes here still work and show up there.', 'Lautstärke, Aktivierungswörter, Timer und Durchsagen kommen vom ESPHome-Gerät in Home Assistant. Änderungen hier gehen weiterhin und erscheinen dort.')}</p></div>`;
function voiceCardHTML(V) {
  return `<div class="card" data-tier="cyan">${head('Voice assistant (Assist)', 'Sprachassistent (Assist)', ['The speaker becomes a voice satellite for Home Assistant. Speech recognition and answers come from Home Assistant; the speaker detects the wake word itself.', 'Der Lautsprecher wird ein Sprach-Satellit für Home Assistant. Spracherkennung und Antworten kommen von Home Assistant; das Aktivierungswort erkennt der Lautsprecher selbst.'])}
    <div id="vo-st">${voiceHTML(false)}</div>
    ${sw('vo-en', V.enabled, 'Enabled', 'Aktiv')}${sw('vo-mute', V.muted, 'Microphone off', 'Mikrofon aus')}
    ${modeFieldHTML(V) + wakeFieldHTML(V)}
    <div class="alarm">${micFieldHTML(V.mic || '')}
      ${fld('vo-duck', 'Lower music meanwhile (dB)', 'Musik solange absenken (dB)', V.duckDB ?? 20, 'type="number" min="0" max="40"', 'duck')}
      <div class="field wide" data-nodirty><span class="field-label">${T('Microphone level', 'Mikrofonpegel')}</span><div class="row"><div class="progress-bar" style="flex:1 1 6rem" aria-hidden="true"><i id="mic-bar" style="width:0%"></i></div><span class="mono small" id="mic-db">${T('not measured', 'nicht gemessen')}</span>
        <button type="button" class="btn btn-outline btn-sm" id="mic-chk">${ico('mic')}${micPoll ? T('Stop', 'Stopp') : T('Check level', 'Pegel prüfen')}</button></div></div></div>
    <div class="row">${saveBtn('vo-save')}<button class="btn btn-outline btn-sm" id="vo-listen">${ico('mic')}${T('Listen now', 'Jetzt zuhören')}</button>${hp(['No echo cancellation: while it answers, the microphone sends silence. Map the action "Voice assistant: listen" to a button for push-to-talk.', 'Keine Echounterdrückung: Während der Antwort schickt das Mikrofon Stille. Für Drücken-und-Sprechen die Aktion „Sprachassistent: zuhören“ auf eine Taste legen.'], tt('Listen now', 'Jetzt zuhören'))}</div></div>`;
}
// das Wort erkennt der Lautsprecher; Home Assistant kann es über ESPHome ebenfalls wählen
const modeFieldHTML = V => `<div class="field"><span class="field-label">${T('Listening', 'Zuhören')}</span>${seg('vo-mode', [['local', 'Wake word on the speaker', 'Aktivierungswort auf dem Lautsprecher'], ['button', 'Only after a button press', 'Nur nach Tastendruck']], V.mode === 'button' ? 'button' : 'local')}</div>`;
function haCardHTML(H) {
  return `<div class="card">${head('Home Assistant for the speaker', 'Home Assistant für den Lautsprecher', ['So that the briefing can speak (text-to-speech) and read templates, the speaker needs the address of Home Assistant and a long-lived access token (profile > security). Recommended: the token of a separate user without administrator rights; speech works, templates and the selection lists need an administrator. A new address needs the token again.', 'Damit das Briefing sprechen (Sprachausgabe) und Vorlagen lesen kann, braucht der Lautsprecher die Adresse von Home Assistant und ein langlebiges Zugriffstoken (Profil > Sicherheit). Empfohlen: das Token eines eigenen Benutzers ohne Administratorrechte; Sprachausgabe geht, Vorlagen und Auswahllisten brauchen einen Administrator. Eine neue Adresse braucht das Token erneut.'])}
    ${hint('Only for the briefing. The speaker works in Home Assistant without it.', 'Nur für das Briefing. In Home Assistant geht der Lautsprecher auch ohne.')}
    ${fld('ha-url', 'Address', 'Adresse', H.url || '', 'placeholder="http://homeassistant.local:8123"')}
    <div class="row"><button type="button" class="btn btn-outline btn-sm" id="ha-find" data-nodirty>${ico('search')}${T('Find Home Assistant', 'Home Assistant suchen')}</button></div><div id="ha-found"></div>
    <div class="field">${lab('ha-tok', 'Token', 'Token', 'token')}<input class="input" id="ha-tok" type="password" autocomplete="off" placeholder="${tt('empty = keep', 'leer = behalten')}"></div>
    ${fld('ha-tts', 'Text-to-speech entity', 'Sprachausgabe-Entität', H.ttsEngine || '', 'list="ha-tts-list" autocomplete="off" placeholder="tts.piper"', 'tts')}
    <p class="small" id="ha-opt-st">${haOptsHTML()}</p>
    <datalist id="ha-tts-list">${(haOpts ? haOpts.tts : []).map(x => `<option value="${esc(x.id)}" label="${esc(x.name)}">`).join('')}</datalist>
    <div class="row">${saveBtn('ha-save')}<button class="btn btn-outline btn-sm" id="ha-test" data-nodirty>${ico('test')}${T('Test connection', 'Verbindung testen')}</button></div><p class="small" id="ha-test-res"></p></div>`;
}
function viewHA() {
  const H = CFG.settings.homeAssistant || {}, V = CFG.settings.voice || {};
  return `<div class="grid">${linkCardHTML()}${managedHTML()}${voiceCardHTML(V)}${wakeCardHTML()}${haCardHTML(H)}${tokensCardHTML()}</div>`;
}
// Mikrofonpegel live: alle 0,8 s ein kurzer Pegel vom gewählten Gerät (oder aus der laufenden Aufnahme des Sprachassistenten)
let micPoll = null;
function startMic() {
  const tickMic = async () => {
    const dev = $('#vo-mic') ? ($('#vo-mic').value || $('#vo-mic-x').value.trim()) : '';
    try {
      const r = await api('/api/audio/level?dev=' + encodeURIComponent(dev));
      const bar = $('#mic-bar'), txt = $('#mic-db'); if (!bar) { stopMic(); return; }
      bar.style.width = Math.max(0, Math.min(100, (r.rms + 60) / 60 * 100)) + '%'; txt.textContent = r.rms <= -119 ? tt('silence', 'Stille') : r.rms.toFixed(0) + ' dBFS';
    } catch (e) { if (!micPoll) return; stopMic(); toast(friendly(e.message), 'error'); const b = $('#mic-chk'); if (b) b.innerHTML = ico('mic') + T('Check level', 'Pegel prüfen'); }
  };
  micPoll = setInterval(tickMic, 800); tickMic();
}
function stopMic() { clearInterval(micPoll); micPoll = null; }
// Auswahllisten: Aufnahmegeräte des Lautsprechers und (mit Adresse und Token) Sprachausgabe aus Home Assistant
let audioIns = null, haOpts = null, haOptsErr = '', haOptsBusy = false;
// ohne Token antwortet /api/ha/options mit 400
const haReady = () => { const H = CFG.settings.homeAssistant || {}; return !!(H.url && H.tokenSet); };
const haOptsHTML = () => !haReady() ? T('Enter address and token to choose entities from Home Assistant.', 'Adresse und Token eintragen, dann lassen sich Entitäten aus Home Assistant auswählen.')
  : haOptsErr ? T('Could not load the lists from Home Assistant: ', 'Listen aus Home Assistant nicht geladen: ') + esc(haOptsErr)
    : haOpts ? T(`From Home Assistant: ${haOpts.tts.length} text-to-speech entities (type or pick).`, `Aus Home Assistant: ${haOpts.tts.length} Sprachausgabe-Entitäten (tippen oder auswählen).`) : T('Loading lists from Home Assistant …', 'Lade Listen aus Home Assistant …');
function micLabel(x) {
  return x.recommended ? tt('Built-in microphones (recommended)', 'Eingebaute Mikrofone (empfohlen)')
    : `${x.name} – ${tt('card', 'Karte')} ${x.card}, ${tt('device', 'Gerät')} ${x.device} (${tt('raw', 'roh')})`;
}
function micFieldHTML(cur) {
  const list = audioIns || [{ id: 'afterparty_mic', recommended: true }];
  const val = cur || 'afterparty_mic', known = list.some(x => x.id === val);
  return `<div class="field wide"><label for="vo-mic">${T('Microphone', 'Mikrofon')}</label><select class="select" id="vo-mic">
      ${list.map(x => `<option value="${esc(x.id)}" ${x.id === val ? 'selected' : ''}>${esc(micLabel(x))}</option>`).join('')}
      <option value="" ${known ? '' : 'selected'}>${tt('Other ALSA device …', 'Anderes ALSA-Gerät …')}</option></select></div>
    <div class="field wide ${known ? 'hidden' : ''}" id="vo-micf"><label for="vo-mic-x">${T('ALSA device', 'ALSA-Gerät')}</label><input class="input" id="vo-mic-x" value="${known ? '' : esc(cur)}" placeholder="plughw:2,0"></div>`;
}
// The lists arrive while someone may already have changed or typed something: draw the page only when nothing is, otherwise
// later (tickHA). Drawing it again would put "Microphone off" and the other voice settings back.
let haLate = false;
function drawHA() {
  haLate = editing() || inFormFocus();
  if (!haLate) render('ha');
}
async function loadHAOptions() {
  let ch = false;
  if (!audioIns) { try { audioIns = await api('/api/audio/inputs'); } catch (e) { audioIns = []; } ch = true; }
  if (!wakeList) { await loadWakeList(); ch = true; }
  if (haReady() && !haOpts && !haOptsErr && !haOptsBusy) {
    haOptsBusy = true;
    try { haOpts = await api('/api/ha/options'); } catch (e) { haOptsErr = e.message; }
    haOptsBusy = false; ch = true;
  }
  if (!ch) return;
  if (shown('briefing') && !inFormFocus()) { collectBriefing(); render('briefing'); }
  if (shown('ha')) drawHA();
}
function bindHA() {
  bindSw($('#view')); bindSeg($('#view'));
  loadHAOptions();
  bindWake(); bindTokens();
  $('#esp-st').onclick = ev => {
    const b = ev.target.closest('[data-link]');
    if (b) act(() => api('/api/settings/haLink', 'PUT', { link: b.dataset.link }));
  };
  $('#vo-mic').onchange = () => $('#vo-micf').classList.toggle('hidden', $('#vo-mic').value !== '');
  $$('#vo-mode button').forEach(b => b.addEventListener('click', () => $('#vo-wwf').classList.toggle('hidden', b.dataset.v !== 'local')));
  $('#mic-chk').onclick = () => { micPoll ? stopMic() : startMic(); $('#mic-chk').innerHTML = ico('mic') + (micPoll ? T('Stop', 'Stopp') : T('Check level', 'Pegel prüfen')); };
  $('#ha-find').onclick = () => discoverInto('ha', $('#ha-found'), f => { $('#ha-url').value = f.url; markDirtyIds(['ha-save']); });
  $('#ha-test').onclick = async () => {
    const out = $('#ha-test-res'); out.textContent = tt('Testing …', 'Teste …');
    try {
      const r = await api('/api/ha/test', 'POST', { url: $('#ha-url').value, token: $('#ha-tok').value });
      out.textContent = !r.ok ? friendly(say(r, 'message')) : tt(`Connected to Home Assistant ${r.version}. `, `Verbunden mit Home Assistant ${r.version}. `)
        + (r.admin ? tt(`Administrator token: templates and lists work (${r.tts} text-to-speech entities).`, `Administrator-Token: Vorlagen und Auswahllisten gehen (${r.tts} Sprachausgabe-Entitäten).`) : friendly(say(r, 'message') || '403'));
    } catch (e) { out.textContent = friendly(e.message); }
  };
  saver('ha-save', async () => { await api('/api/settings/homeAssistant', 'PUT', { url: $('#ha-url').value.trim(), token: $('#ha-tok').value.trim(), ttsEngine: $('#ha-tts').value.trim() }); $('#ha-tok').value = ''; await loadCfg(); haOpts = null; haOptsErr = ''; dirty = false; loadHAOptions(); });
  let muted0 = swVal('vo-mute');
  saver('vo-save', async () => {
    const wc = wakeChoice(), muted = swVal('vo-mute');
    await api('/api/settings/voice', 'PUT', { ...(CFG.settings.voice || {}), enabled: swVal('vo-en'), muted: muted && !muted0, mode: segVal('vo-mode'), wakeWords: wc.wakeWords, wakeOff: wc.wakeOff, mic: $('#vo-mic').value || $('#vo-mic-x').value.trim(), duckDB: +$('#vo-duck').value || 0 });
    if (!muted && muted0) await api('/api/voice/mute', 'POST', { muted }); // on: only when changed here
    muted0 = muted;
    await loadCfg();
  });
  $('#vo-listen').onclick = () => act(() => api('/api/voice/listen', 'POST', {}));
}

function tickHA() {
  patch($('#vo-st'), voiceHTML(false));
  patch($('#esp-st'), espHTML());
  tickWake();
  if (haLate) drawHA();
}

PAGES.ha = { view: viewHA, bind: bindHA, tick: tickHA, leave: next => { stopMic(); leaveSystem(next); } };
