'use strict';
// Aktivierungswörter (Bereich Home Assistant): zwei Plätze wie in Home Assistant, eingebaute und eigene Modelle (hochgeladen, per
// Link, aus Home Assistant), Ausblenden, Löschen, Probe. Liste von GET /api/voice/wake-words.

let wakeList = null;
const wakeOffered = () => {
  const L = wakeList || { models: [], offered: [] };
  return L.models.filter(m => L.offered.includes(m.name));
};
// Plätze der Einstellungen (ältere kennen nur wakeWord)
const wakeSlotsOf = V => V.wakeOff ? [] : (V.wakeWords && V.wakeWords.length ? V.wakeWords : [V.wakeWord || 'hey_jarvis']);

// Zwei Plätze, je auch "keines"; solange die Liste fehlt, die eingestellten
function wakeFieldHTML(V) {
  const slots = wakeSlotsOf(V), off = wakeOffered();
  const list = off.length ? off : slots.map(n => ({ name: n, phrase: n }));
  const sel = (id, cur, label, help) => `<div class="field"><div class="lab"><label for="${id}">${label}</label>${hp(help)}</div><select class="select" id="${id}">
      <option value="" ${cur ? '' : 'selected'}>${tt('No wake word', 'Kein Aktivierungswort')}</option>
      ${list.map(x => `<option value="${esc(x.name)}" ${x.name === cur ? 'selected' : ''}>${esc(x.phrase)}</option>`).join('')}</select></div>`;
  const prob = wakeList && wakeList.problem ? `<p class="small" data-state="warn">${esc(tt(wakeList.problem, wakeList.problemDe))}</p>` : '';
  return `<div class="${V.mode === 'local' ? '' : 'hidden'}" id="vo-wwf">${sel('vo-ww', slots[0] || '', T('Wake word', 'Aktivierungswort'))}
    ${sel('vo-ww2', slots[1] || '', T('Second wake word', 'Zweites Aktivierungswort'), ['In Home Assistant each wake word can start its own assistant. With no wake word the speaker listens only after a button press.', 'In Home Assistant kann jedes Aktivierungswort einen eigenen Assistenten starten. Ohne Aktivierungswort hört der Lautsprecher nur nach einem Tastendruck zu.'])}${prob}</div>`;
}
// wakeChoice: beide Plätze als Felder des Sprachbereichs (wakeWord ergänzt der Lautsprecher für ältere Versionen)
function wakeChoice() {
  const w = [...new Set([$('#vo-ww').value, $('#vo-ww2').value].filter(Boolean))];
  return { wakeWords: w, wakeOff: w.length === 0 };
}

const wakeSource = m => m.source === 'builtin' ? T('built-in', 'eingebaut') : m.source === 'ha' ? T('from Home Assistant', 'aus Home Assistant') : T('own', 'eigenes');
const kb = n => Math.round(n / 1024) + ' KB';
function wakeTestHTML() {
  const t = (S && S.voice && S.voice.wakeTest) || null;
  if (!t) return '';
  const pct = Math.round(t.level * 100), cut = Math.round(t.cutoff * 100);
  return `<div class="field wide"><span class="field-label">${T('Test', 'Probe')}: ${esc(t.name)} – ${T(`${t.left} s left, say the wake word`, `noch ${t.left} s, Aktivierungswort sagen`)}</span>
    <div class="progress-bar" aria-hidden="true"><div style="width:${pct}%"></div></div>
    <p class="mono small">${T(`value ${pct} %, highest ${Math.round(t.peak * 100)} %, fires above ${cut} %, heard ${t.hits}×`, `Wert ${pct} %, höchster ${Math.round(t.peak * 100)} %, schlägt über ${cut} % an, gehört ${t.hits}×`)}</p></div>`;
}
function wakeItemHTML(m, active) {
  const err = m.error ? `<div class="s" data-state="warn">${esc(tt(m.error, m.errorDe))}</div>` : '';
  const loose = m.warning ? `<div class="s" data-state="warn">${esc(tt(m.warning, m.warningDe))}</div>` : '';
  const facts = [wakeSource(m), m.size ? kb(m.size) : '', m.msPerStep ? T(`${m.msPerStep.toFixed(1)} ms per step`, `${m.msPerStep.toFixed(1)} ms je Schritt`) : ''].filter(Boolean).join(' · ');
  const b = (act, label) => `<button type="button" class="btn btn-outline btn-sm" data-ww="${esc(m.name)}" data-act="${act}">${label}</button>`;
  const btns = [!m.error && !m.hidden ? b('test', T('Test', 'Probe')) : '',
    m.source === 'builtin' ? b(m.hidden ? 'show' : 'hide', m.hidden ? T('Show', 'Einblenden') : T('Hide', 'Ausblenden')) : '',
    m.source !== 'builtin' && m.error ? b('check', T('Check again', 'Erneut prüfen')) : '',
    m.source !== 'builtin' ? b('delete', T('Delete', 'Löschen')) : ''].join('');
  return `<div class="item"><div><div class="t">${esc(m.phrase)} <span class="mono small">${esc(m.name)}</span>${active ? ` <span class="pill" data-state="applied">${T('in use', 'aktiv')}</span>` : ''}${m.hidden ? ` <span class="pill" data-state="off">${T('hidden', 'ausgeblendet')}</span>` : ''}</div>
    <div class="s">${facts}</div>${err}${loose}</div><div class="row">${btns}</div></div>`;
}
function wakeListHTML() {
  const L = wakeList;
  return !L ? `<p>${T('Loading …', 'Lade …')}</p>` : `<div class="list">${L.models.map(m => wakeItemHTML(m, L.active.includes(m.name))).join('')}</div>
    <p class="small">${T(`Own models: ${L.count} of ${L.maxCount}, ${kb(L.bytes)} of ${kb(L.maxBytes)}.`, `Eigene Modelle: ${L.count} von ${L.maxCount}, ${kb(L.bytes)} von ${kb(L.maxBytes)}.`)}</p>`;
}
function wakeCardHTML() {
  return `<div class="card" data-tier="cyan">${head('Wake words', 'Aktivierungswörter', ['The words the speaker listens for (microWakeWord, version 2). Wake words offered by Home Assistant appear in its wake word list and download when chosen there. Each new model is checked first: it must load within the limits, stay silent on silence, other speech and noise, and be fast enough.', 'Die Wörter, auf die der Lautsprecher hört (microWakeWord, Version 2). Aktivierungswörter, die Home Assistant anbietet, stehen in seiner Liste und werden geladen, sobald sie dort gewählt sind. Jedes neue Modell wird zuerst geprüft: Es muss in den Grenzen laden, bei Stille, anderer Sprache und Rauschen still bleiben und schnell genug sein.'])}
    <div id="ww-test">${wakeTestHTML()}</div>
    <div id="ww-list">${wakeListHTML()}</div>
    <details class="more" data-nodirty><summary>${T('Add your own model', 'Eigenes Modell hinzufügen')}</summary>
      <p class="small">${T('Upload a model file, or load it from a link.', 'Modelldatei hochladen oder über einen Link laden.')}</p>
      <div class="field wide"><label for="ww-model">${T('Model file (.tflite)', 'Modelldatei (.tflite)')}</label><input class="input" type="file" id="ww-model" accept=".tflite"></div>
      <div class="field wide"><label for="ww-json">${T('Description (.json, optional)', 'Beschreibung (.json, freiwillig)')}</label><input class="input" type="file" id="ww-json" accept=".json,application/json"></div>
      <div class="alarm">${fld('ww-phrase', 'Wake word (without description)', 'Aktivierungswort (ohne Beschreibung)', '', 'maxlength="40" placeholder="Hey Computer"')}
        ${fld('ww-cut', 'Probability cutoff', 'Schwelle', '0.97', 'type="number" min="0.01" max="0.995" step="0.01"')}
        ${fld('ww-win', 'Sliding window', 'Fenster', '5', 'type="number" min="1" max="20"')}</div>
      <div class="row"><button type="button" class="btn btn-outline btn-sm" id="ww-up">${T('Upload and check', 'Hochladen und prüfen')}</button></div>
      <div class="field wide"><label for="ww-url">${T('Link to the description (.json); the model is loaded from next to it', 'Link auf die Beschreibung (.json); das Modell wird daneben geladen')}</label><input class="input" id="ww-url" placeholder="https://…/hey_computer.json"></div>
      <div class="field wide"><label for="ww-sha">${T('SHA-256 of the model (optional)', 'SHA-256 des Modells (freiwillig)')}</label><input class="input mono" id="ww-sha" maxlength="64"></div>
      <div class="row"><button type="button" class="btn btn-outline btn-sm" id="ww-fetch">${T('Load and check', 'Laden und prüfen')}</button></div>
      <p class="mono small" id="ww-res" role="status"></p></details></div>`;
}
async function loadWakeList() {
  try { wakeList = await api('/api/voice/wake-words'); } catch (e) { wakeList = wakeList || null; }
}
// nach einer Änderung: Liste neu, Karte und Plätze neu zeichnen (Eingaben der Plätze bleiben, wenn ungespeichert)
async function wakeRefresh() {
  await loadWakeList();
  if (!shown('ha')) return;
  patch($('#ww-list'), wakeListHTML());
  bindWakeItems();
  if (!inFormFocus() && !dirty) { const V = CFG.settings.voice || {}; $('#vo-wwf').outerHTML = wakeFieldHTML(V); }
}
async function wakeAct(m, act) {
  const p = '/api/voice/wake-words/' + encodeURIComponent(m);
  if (act === 'delete' && !await ask(tt(`Delete the wake word ${m}?`, `Aktivierungswort ${m} löschen?`), tt('Delete', 'Löschen'), true)) return;
  try {
    if (act === 'delete') await api(p, 'DELETE');
    else if (act === 'hide' || act === 'show') await api(p + '/hidden', 'PUT', { hidden: act === 'hide' });
    else await api(p + '/' + act, 'POST', {});
    toast(act === 'test' ? tt('Say the wake word now', 'Jetzt das Aktivierungswort sagen') : tt('Done', 'Erledigt'), 'ok');
  } catch (e) { toast(friendly(e.message), 'error'); }
  wakeRefresh();
}
function bindWakeItems() { $$('#ww-list [data-ww]').forEach(b => { b.onclick = () => wakeAct(b.dataset.ww, b.dataset.act); }); }
// Ergebnis des Prüfens zeigen (mit gemessener Prüfsumme: bei einem Link ohne Prüfsumme die einzige Bestätigung), dazu
// die Warnung bei zu lockerer Schwelle oder zu kurzem Fenster
function wakeDone(r) {
  const m = r.model || {};
  const loose = m.warning ? ' ' + tt(`Warning: ${m.warning}.`, `Warnung: ${m.warningDe}.`) : '';
  $('#ww-res').textContent = tt(`Installed: ${m.phrase} (${m.name}), SHA-256 ${m.sha256}.`, `Installiert: ${m.phrase} (${m.name}), SHA-256 ${m.sha256}.`) + loose;
  wakeRefresh();
}
function bindWake() {
  bindWakeItems();
  if (wakeList) wakeRefresh(); // neu gezeichnet nach einer Änderung von außen (z. B. ein Wort aus Home Assistant geladen)
  $('#ww-up').onclick = async () => {
    const f = $('#ww-model').files[0], j = $('#ww-json').files[0];
    if (!f) { toast(tt('Choose a model file (.tflite)', 'Modelldatei (.tflite) wählen'), 'error'); return; }
    const fd = new FormData(); fd.append('model', f);
    if (j) fd.append('manifest', j);
    fd.append('phrase', $('#ww-phrase').value.trim()); fd.append('cutoff', $('#ww-cut').value); fd.append('window', $('#ww-win').value);
    $('#ww-res').textContent = tt('Checking …', 'Prüfe …');
    try { wakeDone(await api('/api/voice/wake-words/upload', 'POST', fd, 0, true)); } catch (e) { $('#ww-res').textContent = friendly(e.message); }
  };
  $('#ww-fetch').onclick = async () => {
    $('#ww-res').textContent = tt('Loading and checking …', 'Lade und prüfe …');
    try { wakeDone(await api('/api/voice/wake-words/fetch', 'POST', { url: $('#ww-url').value.trim(), sha256: $('#ww-sha').value.trim() })); }
    catch (e) { $('#ww-res').textContent = friendly(e.message); }
  };
}
function tickWake() { const el = $('#ww-test'); if (el) patch(el, wakeTestHTML()); }
