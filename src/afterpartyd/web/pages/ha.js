'use strict';
// Bereich „Home Assistant“

// nur mit ESPHome: API aus ist dann ein Fehler
const espHTML = () => { const e = S.esphome || {}; return !e.on ? `<div class="callout callout-warn"><b>${T('ESPHome API is not running', 'ESPHome-API läuft nicht')}</b>${e.error ? ': ' + esc(say(e, 'error')) : ''}</div>` : `<p class="mono">${e.connected ? T('ESPHome: Home Assistant connected', 'ESPHome: Home Assistant verbunden') : T('ESPHome: waiting for Home Assistant (port 6053)', 'ESPHome: wartet auf Home Assistant (Port 6053)')}</p>`; };
const openIf = c => (c ? ' open' : '');
const mqttHTML = () => S.mqtt ? T('Connected to the MQTT broker.', 'Mit dem MQTT-Broker verbunden.') : T('Not connected.', 'Nicht verbunden.');
// ESPHome: Wyoming und API-Schlüssel sind aus (auth.go, voice.go), ihre Karten stehen unter einer Klappe
const espMode = () => (CFG.settings.homeAssistant || {}).link === 'esphome';
function linkCardHTML(H) {
  const esp = espMode(), [st, stL] = healthHA();
  return `<div class="card" data-tier="yellow">${head('Connection', 'Anbindung', 'halink')}
    <div class="field"><span class="field-label">${T('Home Assistant uses', 'Home Assistant nutzt')}</span>${seg('ha-link', [['legacy', 'Afterparty integration and Wyoming', 'Afterparty-Integration und Wyoming'], ['esphome', 'ESPHome', 'ESPHome']], H.link || 'legacy')}</div>
    <div id="esp-st">${esp ? espHTML() : `<p class="mono" data-state="${st}">${stL}${st === 'off' ? ' · ' + T('the speaker works on its own', 'der Lautsprecher arbeitet für sich') : ''}</p>`}</div>
    <details class="more"><summary>${T('How to set it up', 'So richtest du es ein')}</summary>
    <p class="small">${T('Afterparty integration (custom_components/afterparty, also via HACS): finds the speaker by itself, needs an API key (card "API keys" below, scope "full"); voice runs over Wyoming (card below).', 'Afterparty-Integration (custom_components/afterparty, auch über HACS): findet den Lautsprecher von selbst, braucht einen API-Schlüssel (Karte „API-Schlüssel“ unten, Umfang „voll“); Sprache läuft über Wyoming (Karte unten).')}</p>
    <p class="small">${T('ESPHome: Home Assistant adds the speaker like its other voice devices (Settings > Devices > Add integration > ESPHome, port 6053, encryption key below). Media player, voice assistant with the wake word on the speaker, light ring, sensors and buttons. API keys and Wyoming are off meanwhile; the allowed Home Assistant address below applies.', 'ESPHome: Home Assistant fügt den Lautsprecher wie seine anderen Sprachgeräte hinzu (Einstellungen > Geräte > Integration hinzufügen > ESPHome, Port 6053, Schlüssel unten). Mediaplayer, Sprachassistent mit dem Aktivierungswort auf dem Lautsprecher, Leuchtring, Sensoren und Knöpfe. API-Schlüssel und Wyoming sind dann aus; es gilt die erlaubte Adresse von Home Assistant unten.')}</p>
    <p class="small">${T('MQTT (below) keeps working in addition.', 'MQTT (unten) funktioniert weiterhin zusätzlich.')}</p></details>
    ${esp ? `<div class="field wide hidden" id="esp-keyf" data-nodirty><label for="esp-key">${T('Encryption key', 'Schlüssel')}</label><input class="input mono" id="esp-key" readonly autocomplete="off"></div>` : ''}
    <div class="row">${saveBtn('link-save')}${esp ? `<button class="btn btn-outline btn-sm" id="esp-show" data-nodirty>${ico('key')}${T('Show ESPHome key', 'ESPHome-Schlüssel zeigen')}</button>` : ''}</div></div>`;
}
const managedHTML = () => `<div class="card" id="ha-managed"><h3>${T('Managed in Home Assistant', 'In Home Assistant verwaltet')}</h3>
    <p class="small">${T('Volume, wake words, timers and announcements come from the ESPHome device in Home Assistant. Changes here still work and show up there.', 'Lautstärke, Aktivierungswörter, Timer und Durchsagen kommen vom ESPHome-Gerät in Home Assistant. Änderungen hier gehen weiterhin und erscheinen dort.')}</p></div>`;
function voiceCardHTML(V, esp) {
  return `<div class="card" data-tier="cyan">${head('Voice assistant (Assist)', 'Sprachassistent (Assist)', ['The speaker becomes a voice satellite for Home Assistant. Speech recognition and answers come from Home Assistant; the wake word is detected on the speaker or by Home Assistant.', 'Der Lautsprecher wird ein Sprach-Satellit für Home Assistant. Spracherkennung und Antworten kommen von Home Assistant; das Aktivierungswort erkennt der Lautsprecher selbst oder Home Assistant.'])}
    <div id="vo-st">${voiceHTML(false)}</div>
    ${sw('vo-en', V.enabled, 'Enabled', 'Aktiv')}${sw('vo-mute', V.muted, 'Microphone off', 'Mikrofon aus')}
    ${esp ? '' : modeFieldHTML(V) + wakeFieldHTML(V)}
    <div class="alarm">${micFieldHTML(V.mic || '')}
      ${fld('vo-area', 'Area (Home Assistant)', 'Bereich (Home Assistant)', V.area || '', 'list="ha-areas" autocomplete="off"', 'area')}
      ${fld('vo-duck', 'Lower music meanwhile (dB)', 'Musik solange absenken (dB)', V.duckDB ?? 20, 'type="number" min="0" max="40"', 'duck')}
      <div class="field wide" data-nodirty><span class="field-label">${T('Microphone level', 'Mikrofonpegel')}</span><div class="row"><div class="progress-bar" style="flex:1 1 6rem" aria-hidden="true"><i id="mic-bar" style="width:0%"></i></div><span class="mono small" id="mic-db">${T('not measured', 'nicht gemessen')}</span>
        <button type="button" class="btn btn-outline btn-sm" id="mic-chk">${ico('mic')}${micPoll ? T('Stop', 'Stopp') : T('Check level', 'Pegel prüfen')}</button></div></div>
      ${fld('vo-allow', 'Home Assistant address (IP)', 'Adresse von Home Assistant (IP)', V.allow, 'placeholder="192.0.2.10" autocomplete="off"', ['Only this address may connect: the voice protocol has no login. Left empty, the address from the Home Assistant URL below is used; without either the voice assistant stays off. While the microphone sends sound, one LED of the light ring is lit.', 'Nur diese Adresse darf sich verbinden: Das Sprachprotokoll kennt keine Anmeldung. Ohne Eintrag gilt die Adresse aus der URL von Home Assistant unten; ohne beides bleibt der Sprachassistent aus. Solange das Mikrofon Ton schickt, leuchtet eine LED des Rings.'])}
      <div class="field"><button class="btn btn-outline btn-sm" id="vo-allow-ha" aria-label="${tt('Look up Home Assistant\'s address', 'Adresse von Home Assistant ermitteln')}">${T('Look up', 'Ermitteln')}</button></div></div>
    <div class="row">${saveBtn('vo-save')}<button class="btn btn-outline btn-sm" id="vo-listen">${ico('mic')}${T('Listen now', 'Jetzt zuhören')}</button>${hp(['No echo cancellation: while it answers, the microphone sends silence. Map the action "Voice assistant: listen" to a button for push-to-talk.', 'Keine Echounterdrückung: Während der Antwort schickt das Mikrofon Stille. Für Drücken-und-Sprechen die Aktion „Sprachassistent: zuhören“ auf eine Taste legen.'], tt('Listen now', 'Jetzt zuhören'))}</div></div>`;
}
// mit ESPHome erkennt der Lautsprecher das Wort, Home Assistant wählt es (voice.go settings())
const modeFieldHTML = V => `<div class="field"><span class="field-label">${T('Listening', 'Zuhören')}</span>${seg('vo-mode', [['local', 'Wake word on the speaker', 'Aktivierungswort auf dem Lautsprecher'], ['wake', 'Wake word in Home Assistant', 'Aktivierungswort in Home Assistant'], ['button', 'Only after a button press', 'Nur nach Tastendruck']], V.mode || 'wake')}</div>`;
const wyomingCardHTML = (V, esp) => `<div class="card" data-for="vo-save">${head('Wyoming', 'Wyoming', 'wyoming')}
    ${esp ? modeFieldHTML(V) + wakeFieldHTML(V) : ''}${fld('vo-port', 'Port', 'Port', V.port || 10700, 'type="number" min="1024" max="65535"')}</div>`;
function haCardHTML(H) {
  return `<div class="card">${head('Home Assistant for the speaker', 'Home Assistant für den Lautsprecher', ['So that the briefing can speak (text-to-speech) and read templates, the speaker needs the address of Home Assistant and a long-lived access token (profile > security). Recommended: the token of a separate user without administrator rights; speech works, templates and the selection lists need an administrator. A new address needs the token again.', 'Damit das Briefing sprechen (Sprachausgabe) und Vorlagen lesen kann, braucht der Lautsprecher die Adresse von Home Assistant und ein langlebiges Zugriffstoken (Profil > Sicherheit). Empfohlen: das Token eines eigenen Benutzers ohne Administratorrechte; Sprachausgabe geht, Vorlagen und Auswahllisten brauchen einen Administrator. Eine neue Adresse braucht das Token erneut.'])}
    ${hint('Used in every connection mode (briefing, allowed address).', 'Gilt in jeder Anbindung (Briefing, erlaubte Adresse).')}
    ${fld('ha-url', 'Address', 'Adresse', H.url || '', 'placeholder="http://homeassistant.local:8123"')}
    <div class="row"><button type="button" class="btn btn-outline btn-sm" id="ha-find" data-nodirty>${ico('search')}${T('Find Home Assistant', 'Home Assistant suchen')}</button></div><div id="ha-found"></div>
    <div class="field">${lab('ha-tok', 'Token', 'Token', 'token')}<input class="input" id="ha-tok" type="password" autocomplete="off" placeholder="${tt('empty = keep', 'leer = behalten')}"></div>
    ${fld('ha-tts', 'Text-to-speech entity', 'Sprachausgabe-Entität', H.ttsEngine || '', 'list="ha-tts-list" autocomplete="off" placeholder="tts.piper"', 'tts')}
    <p class="small" id="ha-opt-st">${haOptsHTML()}</p>
    <datalist id="ha-tts-list">${(haOpts ? haOpts.tts : []).map(x => `<option value="${esc(x.id)}" label="${esc(x.name)}">`).join('')}</datalist>
    <datalist id="ha-areas">${(haOpts ? haOpts.areas : []).map(x => `<option value="${esc(x.name)}">`).join('')}</datalist>
    <div class="row">${saveBtn('ha-save')}<button class="btn btn-outline btn-sm" id="ha-test" data-nodirty>${ico('test')}${T('Test connection', 'Verbindung testen')}</button></div><p class="small" id="ha-test-res"></p></div>`;
}
function mqttCardHTML(m, H) {
  return `<div class="card">${head('MQTT', 'MQTT', ['Enter the broker that Home Assistant uses (Mosquitto add-on). The speaker then shows up automatically as a device with volume, mute, web radio, Bluetooth pairing, timers, alarm buttons, sensors (temperature, Wi-Fi, uptime) and button events.', 'Trage den Broker ein, den Home Assistant nutzt (Mosquitto-Add-on). Der Lautsprecher erscheint dann automatisch als Gerät mit Lautstärke, Stumm, Webradio, Bluetooth-Kopplung, Timern, Wecker-Tasten, Sensoren (Temperatur, WLAN, Laufzeit) und Tasten-Ereignissen.'])}
    <div class="lab"><span class="small" id="mq-st">${mqttHTML()}</span>${hp(can('ring') ? ['Also offered: the light ring as a light (colour, brightness, effects), announcements (text entity: audio address or chime / bell / beep), sleep timer, now playing, briefing and voice buttons.', 'Außerdem: der Leuchtring als Licht (Farbe, Helligkeit, Effekte), Durchsagen (Text-Entität: Audio-Adresse oder chime / bell / beep), Schlummertimer, „Läuft gerade“, Knöpfe für Briefing und Sprachassistent.'] : ['Also offered: announcements (text entity: audio address or chime / bell / beep), sleep timer, now playing, briefing and voice buttons.', 'Außerdem: Durchsagen (Text-Entität: Audio-Adresse oder chime / bell / beep), Schlummertimer, „Läuft gerade“, Knöpfe für Briefing und Sprachassistent.'], tt('MQTT', 'MQTT'))}</div>
    ${sw('m-en', m.enabled, 'Enabled', 'Aktiv')}
    <div class="row"><button type="button" class="btn btn-outline btn-sm" id="m-find" data-nodirty>${ico('search')}${T('Find broker', 'Broker suchen')}</button></div><div id="m-found"></div>
    <div class="alarm">${fld('m-host', 'Broker host', 'Broker-Adresse', m.host || ((H.url || '').match(/\/\/([^:/]+)/) || [])[1] || '', 'placeholder="homeassistant.local"', 'broker')}${fld('m-port', 'Port', 'Port', m.port, 'type="number"')}
      ${fld('m-user', 'User', 'Benutzer', m.user)}<div class="field"><label for="m-pass">${T('Password', 'Passwort')}</label><input class="input" id="m-pass" type="password" autocomplete="new-password" placeholder="${tt('empty = keep', 'leer = behalten')}"></div>
      ${fld('m-disc', 'Discovery prefix', 'Präfix', m.discovery, 'placeholder="homeassistant"', 'discovery')}</div>
    <details class="more"${openIf(m.tls)}><summary>${T('Encryption', 'Verschlüsselung')}</summary>
    ${sw('m-tls', m.tls, 'Encrypted (TLS, port 8883)', 'Verschlüsselt (TLS, Port 8883)')}${sw('m-ins', m.insecure, 'Accept self-signed broker certificate', 'Selbst signiertes Broker-Zertifikat annehmen')}</details>
    <div class="row">${saveBtn('m-save')}</div></div>`;
}
function viewHA() {
  const m = CFG.settings.mqtt, H = CFG.settings.homeAssistant || {}, V = CFG.settings.voice || {}, esp = espMode();
  const other = tokensCardHTML() + wyomingCardHTML(V, esp) + mqttCardHTML(m, H);
  return `<div class="grid">${linkCardHTML(H)}${esp ? managedHTML() : ''}${voiceCardHTML(V, esp)}${wakeCardHTML()}${haCardHTML(H)}${esp ? '' : other}</div>
  ${esp ? `<details class="more other" id="ha-other"><summary>${T('Other ways to connect', 'Andere Wege der Anbindung')}</summary>
    <p class="small">${T('Wyoming, API keys and MQTT: off or not needed while Home Assistant uses ESPHome.', 'Wyoming, API-Schlüssel und MQTT: aus oder nicht nötig, solange Home Assistant ESPHome nutzt.')}</p><div class="grid">${other}</div></details>` : ''}`;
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
    } catch (e) { stopMic(); toast(friendly(e.message), 'error'); const b = $('#mic-chk'); if (b) b.innerHTML = ico('mic') + T('Check level', 'Pegel prüfen'); }
  };
  micPoll = setInterval(tickMic, 800); tickMic();
}
function stopMic() { clearInterval(micPoll); micPoll = null; }
// Auswahllisten: Aufnahmegeräte des Lautsprechers und (mit Adresse und Token) Sprachausgabe und Bereiche aus Home Assistant
let audioIns = null, haOpts = null, haOptsErr = '', haOptsBusy = false;
// ohne Token antwortet /api/ha/options mit 400
const haReady = () => { const H = CFG.settings.homeAssistant || {}; return !!(H.url && H.tokenSet); };
const haOptsHTML = () => !haReady() ? T('Enter address and token below to choose entities and areas from Home Assistant.', 'Adresse und Token eintragen, dann lassen sich Entitäten und Bereiche aus Home Assistant auswählen.')
  : haOptsErr ? T('Could not load the lists from Home Assistant: ', 'Listen aus Home Assistant nicht geladen: ') + esc(haOptsErr)
    : haOpts ? T(`From Home Assistant: ${haOpts.tts.length} text-to-speech entities, ${haOpts.areas.length} areas (type or pick).`, `Aus Home Assistant: ${haOpts.tts.length} Sprachausgabe-Entitäten, ${haOpts.areas.length} Bereiche (tippen oder auswählen).`) : T('Loading lists from Home Assistant …', 'Lade Listen aus Home Assistant …');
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
async function loadHAOptions() {
  let ch = false;
  if (!audioIns) { try { audioIns = await api('/api/audio/inputs'); } catch (e) { audioIns = []; } ch = true; }
  if (!wakeList) { await loadWakeList(); ch = true; }
  if (haReady() && !haOpts && !haOptsErr && !haOptsBusy) {
    haOptsBusy = true;
    try { haOpts = await api('/api/ha/options'); } catch (e) { haOptsErr = e.message; }
    haOptsBusy = false; ch = true;
  }
  if (!ch || inFormFocus()) return;
  if (shown('briefing')) { collectBriefing(); render('briefing'); }
  if (shown('ha')) render('ha');
}
function bindHA() {
  bindSw($('#view')); bindSeg($('#view'));
  loadHAOptions();
  bindWake(); bindTokens();
  $('#vo-mic').onchange = () => $('#vo-micf').classList.toggle('hidden', $('#vo-mic').value !== '');
  $$('#vo-mode button').forEach(b => b.addEventListener('click', () => $('#vo-wwf').classList.toggle('hidden', b.dataset.v !== 'local')));
  $('#mic-chk').onclick = () => { micPoll ? stopMic() : startMic(); $('#mic-chk').innerHTML = ico('mic') + (micPoll ? T('Stop', 'Stopp') : T('Check level', 'Pegel prüfen')); };
  $('#ha-find').onclick = () => discoverInto('ha', $('#ha-found'), f => { $('#ha-url').value = f.url; markDirtyIds(['ha-save']); });
  $('#m-find').onclick = () => discoverInto('mqtt', $('#m-found'), f => { $('#m-host').value = f.host; $('#m-port').value = f.port; markDirtyIds(['m-save']); });
  $('#ha-test').onclick = async () => {
    const out = $('#ha-test-res'); out.textContent = tt('Testing …', 'Teste …');
    try {
      const r = await api('/api/ha/test', 'POST', { url: $('#ha-url').value, token: $('#ha-tok').value });
      out.textContent = !r.ok ? friendly(say(r, 'message')) : tt(`Connected to Home Assistant ${r.version}. `, `Verbunden mit Home Assistant ${r.version}. `)
        + (r.admin ? tt(`Administrator token: templates and lists work (${r.tts} text-to-speech entities).`, `Administrator-Token: Vorlagen und Auswahllisten gehen (${r.tts} Sprachausgabe-Entitäten).`) : friendly(say(r, 'message') || '403'));
    } catch (e) { out.textContent = friendly(e.message); }
  };
  $('#m-tls').addEventListener('change', () => { const p = $('#m-port'); if (p.value === '1883' || p.value === '8883' || !p.value) p.value = swVal('m-tls') ? 8883 : 1883; });
  saver('m-save', async () => {
    await api('/api/settings/mqtt', 'PUT', { enabled: swVal('m-en'), host: $('#m-host').value.trim(), port: +$('#m-port').value || 1883, user: $('#m-user').value, pass: $('#m-pass').value, discovery: $('#m-disc').value.trim() || 'homeassistant', tls: swVal('m-tls'), insecure: swVal('m-ins') });
    await loadCfg();
  });
  saver('ha-save', async () => { await api('/api/settings/homeAssistant', 'PUT', { url: $('#ha-url').value.trim(), token: $('#ha-tok').value.trim(), ttsEngine: $('#ha-tts').value.trim() }); $('#ha-tok').value = ''; await loadCfg(); haOpts = null; haOptsErr = ''; dirty = false; loadHAOptions(); });
  saver('vo-save', async () => {
    const wc = wakeChoice();
    await api('/api/settings/voice', 'PUT', { enabled: swVal('vo-en'), muted: swVal('vo-mute'), mode: segVal('vo-mode'), wakeWords: wc.wakeWords, wakeOff: wc.wakeOff, mic: $('#vo-mic').value || $('#vo-mic-x').value.trim(), area: $('#vo-area').value.trim(), allow: $('#vo-allow').value.trim(), duckDB: +$('#vo-duck').value || 0, port: +$('#vo-port').value || 10700 });
    await loadCfg();
  });
  $('#vo-listen').onclick = () => act(() => api('/api/voice/listen', 'POST', {}));
  saver('link-save', async () => { await api('/api/settings/haLink', 'PUT', { link: segVal('ha-link') }); await loadCfg(); });
  // Schlüssel nur auf Wunsch zeigen (die Antwort geht nur an eine angemeldete Sitzung)
  if ($('#esp-show')) $('#esp-show').onclick = () => act(async () => { const r = await api('/api/esphome/key'); $('#esp-key').value = r.key; $('#esp-keyf').classList.remove('hidden'); });
  // Name in der URL: einmal auflösen und anzeigen; gilt erst nach Speichern (afterpartyd löst selbst nie auf)
  $('#vo-allow-ha').onclick = () => act(async () => { const r = await api('/api/voice/ha-address', 'POST', {}); $('#vo-allow').value = r.addresses; markDirtyIds(['vo-save']); }, tt('Check the address, then save', 'Adresse prüfen, dann speichern'));
}

function tickHA() {
  patch($('#mq-st'), mqttHTML());
  patch($('#vo-st'), voiceHTML(false));
  if (espMode()) patch($('#esp-st'), espHTML());
  tickWake();
}

PAGES.ha = { view: viewHA, bind: bindHA, tick: tickHA, leave: next => { stopMic(); leaveSystem(next); } };
