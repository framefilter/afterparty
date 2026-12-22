'use strict';
// Die Weboberfläche übersteht kurze Netzausfälle (WLAN-Wechsel des Lautsprechers): kein Neuladen, keine verlorene
// Eingabe, kein Flackern; die Kopfzeile zeigt „verbindet neu“, danach geht es still weiter. Neu geladen wird nur,
// wenn der Lautsprecher selbst die Sitzung ablehnt, und auch dann nicht über ungespeicherte Eingaben hinweg.
//   node tests/webui_conn_test.js
const { load, STATUS, SETTINGS } = require('./webui_fake.js');

let fails = 0;
const ok = (cond, msg) => { console.log((cond ? 'ok     ' : 'FEHLER ') + msg); if (!cond) fails++; };

const RECONNECTING = /reconnecting/;
const open = B => B.sources.filter(s => s.readyState !== 2).length;
const running = () => { const s = STATUS(); s.timers = [{ id: 't1', name: 'Tea', remaining: 300, total: 300 }]; return s; };
// Netz weg: jede Anfrage scheitert; hang: jede Anfrage bleibt ohne Antwort
const down = () => { throw new Error('offline'); };
const hang = () => undefined;
const up = p => (p === '/api/settings' ? { status: 200, body: SETTINGS() } : { status: 200, body: running() });

async function start(opts) {
  const B = load({ hash: '#/network', net: up, ...opts }); await B.flush();
  B.es().emit('status', running()); await B.flush();
  return B;
}

// Ausfall mit mehreren Fehlermeldungen hintereinander, danach wieder Netz
async function outage() {
  const B = await start();
  const views = B.views;
  B.net = down;
  const first = B.es();
  try { first.fail(); first.fail(); ok(true, 'zwei Fehlermeldungen hintereinander: kein Absturz'); } catch (e) { ok(false, 'zwei Fehlermeldungen hintereinander: ' + e.message); }
  await B.flush();
  ok(RECONNECTING.test(B.el('#conn').innerHTML), 'Ausfall: Kopfzeile zeigt „verbindet neu“');
  await B.advance(3000); // der Timer zählt jede Sekunde herunter und zeichnet die Kopfzeile
  ok(RECONNECTING.test(B.el('#conn').innerHTML), 'Ausfall: „verbindet neu“ bleibt, während ein Timer läuft');
  await B.advance(20000);
  B.sources.forEach(s => { if (s.readyState !== 2) { try { s.fail(); } catch (e) { ok(false, e.message); } } });
  ok(open(B) <= 1, 'Ausfall: höchstens ein Ereignisstrom zugleich');
  B.net = up;
  await B.advance(9000);
  ok(open(B) === 1, 'wieder Netz: genau ein offener Ereignisstrom (' + open(B) + ')');
  const before = B.requests.length;
  B.es().emit('status', running()); await B.flush();
  ok(!RECONNECTING.test(B.el('#conn').innerHTML), 'wieder Netz: Kopfzeile wieder normal');
  ok(B.run('pollTimer') === null, 'wieder Netz: Abfrage gestoppt');
  ok(B.requests.slice(before).some(r => r.path === '/api/settings'), 'wieder Netz: verpasste Einstellungen nachgeladen');
  ok(B.reloads === 0, 'kein Neuladen');
  ok(B.views === views, 'Ansicht nicht neu gezeichnet (kein Flackern)');
}

// WLAN-Ausfall ohne Fehlermeldung: der Strom bleibt stumm. Er wird ersetzt, hängende Abfragen stauen sich nicht.
async function quietStream() {
  const B = await start();
  B.net = hang;
  const first = B.es();
  await B.advance(60000);
  ok(first.readyState === 2 && B.sources.length > 1, 'stummer Strom: ersetzt');
  ok(RECONNECTING.test(B.el('#conn').innerHTML), 'stummer Strom: Kopfzeile zeigt „verbindet neu“');
  ok(B.hanging <= 2, 'hängende Abfragen stauen sich nicht (' + B.hanging + ' offen)');
  ok(open(B) <= 1, 'stummer Strom: höchstens ein Ereignisstrom zugleich');
}

// 401 von etwas anderem als dem Lautsprecher (Proxy, Portal): kein Neuladen
async function foreign401() {
  const B = await start();
  B.net = () => ({ status: 401, body: undefined });
  B.es().fail(); await B.advance(12000);
  ok(B.reloads === 0, 'fremdes 401 im Ausfall: kein Neuladen');
  B.savers = { 'd-save': () => B.run("api('/api/settings/device', 'PUT', {})") };
  B.run('render(); markDirtyIds(["d-save"])');
  await B.run('saveAll()'); await B.flush();
  ok(B.reloads === 0 && B.toasts().some(t => t.startsWith('error:')), 'fremdes 401 beim Speichern: Fehlerhinweis, kein Neuladen');
}

// Sitzung wirklich abgelaufen (401 {"error":"login"} vom Lautsprecher)
async function sessionGone() {
  const login = () => ({ status: 401, body: { error: 'login', errorEn: 'login' } });
  const B = await start();
  B.run('markDirtyIds(["d-save"])');
  B.net = login;
  B.es().fail(); await B.advance(1000);
  ok(B.toasts().some(t => t.startsWith('error:') && /sign in/i.test(t)), 'Sitzung weg, ungespeicherte Eingabe: Hinweis zum Anmelden');
  await B.advance(30000);
  ok(B.reloads === 0, 'Sitzung weg, ungespeicherte Eingabe: kein Neuladen');
  const C = await start();
  C.net = login;
  C.es().fail(); await C.advance(1000);
  ok(C.reloads >= 1, 'Sitzung weg, nichts ungespeichert: zur Anmeldung neu geladen');
}

(async () => {
  await outage();
  await quietStream();
  await foreign401();
  await sessionGone();
  process.exit(fails ? 1 : 0);
})().catch(e => { console.error(e); process.exit(1); });
