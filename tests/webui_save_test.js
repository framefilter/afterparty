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
const { load, SETTINGS } = require('./webui_fake.js');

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

(async () => {
  deviceCopies();
  voiceWakeFields();
  await keepsAfterPartialFailure();
  await reportsHangingSave();
  await savedStaysSaved();
  await langKeepsInput();
  process.exit(fails ? 1 : 0);
})().catch(e => { console.error(e); process.exit(1); });
