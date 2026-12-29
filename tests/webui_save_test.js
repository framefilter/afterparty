'use strict';
// Speichern in der Weboberfläche.   node tests/webui_save_test.js
// - Eine Seite schickt vom Gerätebereich (PUT /api/settings/device) nur die Felder, die sie selbst zeigt. Eine
//   mitgeschickte Kopie der übrigen Felder kann veraltet sein (zweiter Browser, verpasste Meldung) und überschriebe
//   dann z. B. die Sendspin-Adresse.
// - Jede Speicherung meldet ein Scheitern sichtbar, auch wenn der Lautsprecher im Netzausfall gar nicht antwortet.
// - Der Sprachbereich (PUT /api/settings/voice) ersetzt alle Felder: die Seite schickt beide Aktivierungswörter und
//   "keines" mit, sonst löschte jede Speicherung das zweite Wort aus Home Assistant.
// - Eingetipptes bleibt stehen, bis es gespeichert oder verworfen ist (geänderte Einstellungen von außen, Sprache).
const fs = require('fs');
const path = require('path');
const { load, SETTINGS, STATUS } = require('./webui_fake.js');

let fails = 0;
const ok = (cond, msg) => { console.log((cond ? 'ok     ' : 'FEHLER ') + msg); if (!cond) fails++; };

function deviceCopies() {
  const dir = path.join(__dirname, '..', 'src', 'afterpartyd', 'web', 'pages');
  for (const f of fs.readdirSync(dir)) {
    const src = fs.readFileSync(path.join(dir, f), 'utf8');
    for (const m of src.matchAll(/api\('\/api\/settings\/device',[^;]*/g)) {
      ok(!/\.\.\.\s*CFG\.device/.test(m[0]), `${f}: Gerätebereich ohne Kopie von CFG.device gespeichert`);
    }
  }
}

function voiceWakeFields() {
  const src = fs.readFileSync(path.join(__dirname, '..', 'src', 'afterpartyd', 'web', 'pages', 'ha.js'), 'utf8');
  const put = (src.match(/api\('\/api\/settings\/voice', 'PUT',[^;]*/) || [''])[0];
  ok(/\bwakeWords:/.test(put) && /\bwakeOff:/.test(put), 'ha.js: Sprachbereich mit beiden Plätzen (wakeWords) und wakeOff gespeichert');
}

// Erst gelingt ein Bereich (lädt die Einstellungen neu), dann scheitert der zweite; danach ändert sich von außen
// etwas. Die Eingabe des gescheiterten Bereichs darf nicht durch den gespeicherten Stand ersetzt werden.
async function keepsAfterPartialFailure() {
  const B = load({ hash: '#/network' }); await B.flush();
  B.savers = { 'w-save': () => B.run('loadCfg()'), 'd-save': () => Promise.reject(new TypeError('Failed to fetch')) };
  B.run('render(); markDirtyIds(["w-save", "d-save"])');
  await B.run('saveAll()'); await B.flush();
  ok(B.toasts().some(t => t.startsWith('error:')) && !B.toasts().includes('ok:Saved'), 'Teil-Fehler: Fehlerhinweis, kein „Gespeichert“ ' + B.toasts());
  const views = B.views;
  const changed = SETTINGS(); changed.settings.timezone = 'Europe/Vienna';
  B.net = p => (p === '/api/settings' ? { status: 200, body: changed } : { status: 200, body: {} });
  B.es().emit('settings', { changed: true }); await B.flush();
  ok(B.views === views, 'geänderte Einstellungen von außen: Ansicht mit ungespeicherter Eingabe nicht neu gezeichnet');
  ok(B.run('dirtySavers.has("d-save")'), 'gescheiterter Bereich bleibt ungespeichert markiert');
}

// Im Netzausfall antwortet der Lautsprecher manchmal gar nicht: die Speicherung meldet das nach einer Frist.
async function reportsHangingSave() {
  const B = load({ hash: '#/network' }); await B.flush();
  B.savers = { 'd-save': () => new Promise(() => {}) };
  B.run('render(); markDirtyIds(["d-save"])');
  B.run('saveAll()');
  await B.advance(21000); // Frist 20 s, der Hinweis steht 4,5 s
  ok(B.toasts().some(t => t.startsWith('error:')), 'hängende Speicherung: Fehlerhinweis nach der Frist ' + B.toasts());
  ok(!B.toasts().includes('ok:Saved'), 'hängende Speicherung: kein „Gespeichert“');
  ok(B.run('dirtySavers.has("d-save") && !$("#savebar").hidden'), 'hängende Speicherung: bleibt ungespeichert, Leiste sichtbar');
}

// Gespeichert ist gespeichert: scheitert danach nur das Nachladen des Status, kommt kein Fehlerhinweis dazu.
async function savedStaysSaved() {
  const B = load({ hash: '#/network' }); await B.flush();
  B.run('render(); markDirtyIds(["d-save"])');
  B.net = () => { throw new Error('offline'); };
  await B.run('saveAll()'); await B.flush();
  ok(JSON.stringify(B.toasts()) === '["ok:Saved"]', 'gespeichert, Status danach nicht erreichbar: nur „Gespeichert“ ' + B.toasts());
}

// Sprache umschalten zeichnet neu, aber nicht über ungespeicherte Eingaben hinweg.
async function langKeepsInput() {
  const B = load({ hash: '#/network' }); await B.flush();
  B.run('markDirtyIds(["d-save"])');
  const views = B.views;
  B.setLang('de');
  ok(B.views === views, 'Sprache gewechselt: ungespeicherte Eingabe nicht neu gezeichnet');
  B.run('discardAll()');
  const v2 = B.views;
  B.setLang('en');
  ok(B.views === v2 + 1, 'Sprache gewechselt ohne Eingabe: neu gezeichnet');
}

// The real pages, with empty answers for what they ask when they open.
const realPages = (opts = {}) => load({ hash: '#/network', pages: true, source: (f, s) => s.replace(/^const (shown|voiceHTML|espHTML)\b/gm, 'let $1'), net: p => ({ status: 200, body: p === '/api/settings' ? SETTINGS() : p === '/api/status' ? STATUS() : p === '/api/peers' ? { peers: [], found: [] } : p === '/api/tokens' ? [] : {} }), ...opts });

// Lists from Home Assistant and the API keys arrive late: they must not draw the voice card again over unsaved changes
// ("Microphone off" jumped back). The page is drawn later, once nothing is unsaved.
async function lateListsKeepVoice() {
  const B = realPages(); await B.flush();
  B.ctx.__drawn = [];
  B.run('render = p => { __drawn.push(p); }; shown = p => p === "ha"; loadCfg = async () => {}; tickWake = () => {}; voiceHTML = () => ""; espHTML = () => ""; bindTokens = () => {}; wakeList = [];');
  B.run('audioIns = null; SAVERS = [{ id: "vo-save" }]; dirtySavers.clear(); dirtySavers.add("vo-save")');
  await B.run('loadHAOptions()'); B.run('tickHA()');
  ok(B.run('__drawn.length') === 0, 'späte Listen: Sprachkarte mit ungespeicherter Änderung nicht neu gezeichnet');
  await B.run('loadTokens()');
  ok(B.run('__drawn.length') === 0, 'API-Schlüssel geladen: Sprachkarte nicht neu gezeichnet');
  B.run('dirtySavers.clear(); dirty = true; tickHA()'); // a key name being typed belongs to no Save button
  ok(B.run('__drawn.length') === 0, 'späte Listen: angefangener Name eines Schlüssels bleibt stehen');
  B.run('dirty = false; tickHA(); tickHA()');
  ok(B.run('__drawn.join()') === 'ha', 'späte Listen: nach dem Speichern einmal nachgeholt ' + B.run('__drawn.join()'));
}

// The Wi-Fi guard's choice of buttons works: without bindSeg a click does nothing, and Save sends the old value.
function choicesAreBound() {
  const page = f => fs.readFileSync(path.join(__dirname, '..', 'src', 'afterpartyd', 'web', 'pages', f), 'utf8');
  ok(/'\/api\/outputs', 'PUT'[^;]*;\s*outSet\+\+;/.test(page('settings.js')), 'settings.js: Ausgabe gewechselt, ältere Antworten gelten nicht mehr');
  ok(/newToken = r\.token; await drawTokens\(\)/.test(page('system.js')), 'system.js: neuer Schlüssel wird immer gezeigt');
  const B = realPages();
  B.ctx.__seg = 0;
  B.run('bindSeg = () => { __seg++; }; bindNetwork()');
  ok(B.run('__seg') > 0, 'network.js: Stufen des WLAN-Wächters reagieren auf Klicks (bindSeg)');
}

// The output card is asked for every 2.5 s but only written when it changed, and never asked twice at a time.
async function outputCardStays() {
  const writes = [];
  const out = { outputs: [], bluetooth: { available: true, devices: [], scanning: false, busy: '' } };
  let answer = true;
  const B = realPages({ onWrite: e => { if (e.sel === '#c-out') writes.push(1); } }); await B.flush();
  const old = B.net;
  let asked = 0;
  B.net = (p, i) => { if (p !== '/api/outputs') return old(p, i); asked++; return answer ? { status: 200, body: out } : undefined; };
  B.run('shown = p => p === "output"');
  const card = B.el('#c-out'); // the help texts really in the card
  card.querySelectorAll = sel => (sel === '.pop' ? [...card.innerHTML.matchAll(/class="pop" id="([^"]+)"/g)].map(m => ({ id: m[1] })) : []);
  await B.run('loadOutputs()');
  const n = writes.length;
  await B.advance(10000);
  ok(n === 1 && writes.length === n && asked > 3, `Ausgabe: unverändert, nicht neu geschrieben (${writes.length}, ${asked} Abfragen)`);
  out.bluetooth.scanning = true;
  await B.advance(3000);
  ok(writes.length === n + 1, 'Ausgabe: Änderung gezeigt');
  answer = false; asked = 0;
  await B.advance(7000);
  ok(asked === 1, `Ausgabe: keine zweite Abfrage, solange eine offen ist (${asked})`);
  answer = true;
  await B.advance(6000);
  ok(asked > 1, 'Ausgabe: nach der Frist wieder abgefragt');
  // an answer that was asked for before the output was switched arrives after it
  B.run('outBusy = false; outData = { new: 1 }');
  const late = B.run('loadOutputs()');
  B.run('outSet++');
  await late;
  ok(B.run('outData.new') === 1, 'Ausgabe: veraltete Antwort nach dem Wechsel verworfen');
}

// The first load fails (the speaker restarts): one message, and the page appears once the speaker answers.
async function firstLoadRetried() {
  let up = false;
  const B = load({ hash: '#/network', net: p => { if (!up) throw new Error('down'); return { status: 200, body: p === '/api/settings' ? SETTINGS() : STATUS() }; } });
  await B.flush();
  let told = B.toasts().length;
  await B.advance(3000);
  up = true;
  const before = B.views;
  await B.advance(20000);
  ok(told === 1 && before === 0 && B.views > 0 && B.es(), `first load failed: retried until the speaker answers (${told} messages, ${B.views} views)`);
}

(async () => {
  deviceCopies();
  await firstLoadRetried();
  choicesAreBound();
  await lateListsKeepVoice();
  await outputCardStays();
  voiceWakeFields();
  await keepsAfterPartialFailure();
  await reportsHangingSave();
  await savedStaysSaved();
  await langKeepsInput();
  process.exit(fails ? 1 : 0);
})().catch(e => { console.error(e); process.exit(1); });
