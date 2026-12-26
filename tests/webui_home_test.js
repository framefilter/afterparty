'use strict';
// Startseite und Rahmen der Weboberfläche.   node tests/webui_home_test.js
// - Die Zustandskacheln (Home Assistant, Music Assistant, WLAN, Version, Aktivierungswörter, Bluetooth) sagen das
//   Richtige: ein Ausfall erscheint als Fehler, nie als „verbunden“.
// - Was läuft, wird maskiert (Titel kommen von fremden Quellen).
// - Ein ausfallender Dienst erscheint als Kachel „Probleme“ (Titel zweisprachig), sonst gibt es sie nicht.
// - Die erste Einrichtung erscheint nur, solange der Lautsprecher nicht eingerichtet ist.
// - Die Navigation hat sechs Bereiche und zeigt nur Teile, die das Gerät kann (Leuchtring, Tasten).
// - Bestätigungen: ohne <dialog> die Rückfrage des Browsers; ungespeicherte Änderungen halten den Seitenwechsel auf,
//   bis bestätigt ist.
const fs = require('fs');
const path = require('path');
const vm = require('vm');
const { load } = require('./webui_fake.js');

const WEB = path.join(__dirname, '..', 'src', 'afterpartyd', 'web');
let fails = 0;
const ok = (cond, msg) => { console.log((cond ? 'ok     ' : 'FEHLER ') + msg); if (!cond) fails++; };

// Seiten-Code ohne Rahmen: core.js, live.js, wake.js, overview.js in einem eigenen Kontext
function home() {
  const ctx = { console, JSON, Math, Date, Promise, Object, Array, Set, Map, WeakMap, String, Number, RegExp, Intl, navigator: { language: 'en' },
    document: { documentElement: { lang: 'en' }, querySelector: () => null, querySelectorAll: () => [] }, confirm: () => 'native', addEventListener() {}, setTimeout, clearTimeout };
  ctx.window = ctx;
  vm.createContext(ctx);
  for (const f of ['core.js', 'live.js', 'pages/wake.js', 'pages/overview.js']) vm.runInContext(fs.readFileSync(path.join(WEB, f), 'utf8'), ctx, { filename: f });
  ctx.run = code => vm.runInContext(code, ctx);
  return ctx;
}
const STATUS = () => ({
  volume: 50, volumeKnown: true, muted: false, device: { link: '', capabilities: ['ring', 'buttons'] }, player: { kind: '' }, alarm: {}, sources: [],
  sys: { services: [] }, wifi: {}, update: {}, voice: { state: 'off' }, esphome: {}, bluetooth: {}, btMode: 'button', timers: [],
});
const SETTINGS = () => ({ settings: { homeAssistant: {}, voice: {}, radio: [] }, version: '1.0' });
const H = home();
const state = (fn, s, c) => { H.S = Object.assign(STATUS(), s); H.CFG = SETTINGS(); if (c) c(H.CFG.settings); H.run('S = this.S; CFG = this.CFG'); return H.run(fn + '()'); };
const st = (fn, s, c) => state(fn, s, c)[0];

// WLAN
ok(st('healthWifi', { wifi: { rssi: -58, freq: 5500, good: true } }) === 'ok', 'WLAN -58 dBm: gut');
ok(st('healthWifi', { wifi: { rssi: -75, freq: 2412 } }) === 'warn', 'WLAN -75 dBm: schwach');
ok(st('healthWifi', { wifi: { rssi: -85 } }) === 'bad', 'WLAN -85 dBm: Fehler');
ok(st('healthWifi', { wifi: { rssi: -55, good: false } }) === 'warn', 'WLAN stark, aber Wächter meldet schlecht: Warnung');
ok(st('healthWifi', { wifi: {} }) === 'off', 'WLAN ohne Messwert: unbekannt, nicht gut');
// Home Assistant
ok(st('healthHA', { esphome: { on: true, connected: true } }) === 'ok', 'ESPHome verbunden');
ok(st('healthHA', { esphome: { on: true, paired: true, connected: false } }) === 'warn', 'hinzugefügt, nicht verbunden: Warnung');
ok(st('healthHA', { esphome: { on: true, paired: false, connected: false } }) === 'off', 'noch nicht hinzugefügt: keine Warnung (geht auch ohne Home Assistant)');
ok(st('healthHA', { esphome: { on: false, error: 'x' } }) === 'bad', 'ESPHome aus mit Fehler: Fehler');
ok(st('healthHA', { esphome: { on: false } }) === 'off', 'ESPHome zu ohne Home Assistant: nicht eingerichtet, kein Fehler');
ok(st('healthHA', {}) === 'off', 'nichts eingerichtet: aus, kein Fehler');
// Music Assistant (Sendspin)
const svc = o => ({ sys: { services: [Object.assign({ group: 'sendspin', enabled: true, running: true }, o)] } });
ok(st('healthMA', svc({})) === 'ok', 'Sendspin läuft: bereit');
ok(st('healthMA', svc({ failing: true, running: false })) === 'bad', 'Sendspin fällt aus: Fehler');
ok(st('healthMA', svc({ enabled: false })) === 'off', 'Sendspin aus');
ok(st('healthMA', svc({ missing: true })) === 'warn', 'Sendspin nicht installiert: Warnung');
// Version
ok(st('healthUpdate', { update: { available: true, latest: '2.0' } }) === 'info' && /2\.0/.test(state('healthUpdate', { update: { available: true, latest: '2.0' } })[1]), 'Update verfügbar, mit Version');
ok(st('healthUpdate', { update: { rolledBack: 'x', available: true } }) === 'warn', 'zurückgenommenes Update geht vor');
ok(st('healthUpdate', { update: { latest: '1.0' } }) === 'ok', 'aktuell');
// Aktivierungswörter
const local = c => { c.voice = { mode: 'local', wakeWords: ['hey_jarvis', 'okay_nabu'] }; };
const ww = state('healthWake', { voice: { state: 'idle', connected: true } }, local);
ok(ww[0] === 'ok' && /Hey Jarvis/.test(ww[1]) && /Okay Nabu/.test(ww[1]), 'zwei Aktivierungswörter genannt: ' + ww[1]);
ok(/No wake word/.test(state('healthWake', { voice: { state: 'idle', connected: true } }, c => { c.voice = { mode: 'local', wakeOff: true }; })[1]), '„Kein Aktivierungswort“ genannt');
ok(st('healthWake', { voice: { state: 'idle', connected: false } }, local) === 'warn', 'Home Assistant nicht verbunden: Warnung');
ok(st('healthWake', { voice: { state: 'off' } }) === 'off', 'Sprachassistent aus');
// Bluetooth
ok(st('healthBT', { sys: { services: [{ process: 'btagent', enabled: false }] } }) === 'off', 'Bluetooth-Agent aus');
ok(st('healthBT', { sys: { services: [{ process: 'btagent', enabled: true }] }, bluetooth: { open: true } }) === 'info', 'Kopplung offen');
// Kopplungsfenster: die Dauer kommt vom Dienst (btagent), nicht aus dem Text; Bluetooth aus: kein Knopf
const btOn = { sys: { services: [{ group: 'bluetooth', process: 'btagent', enabled: true }] } };
const bt5 = state('btHTML', Object.assign({ bluetooth: { window: 300 } }, btOn));
ok(/Open pairing for 5 minutes/.test(bt5) && /Kopplung für 5 Minuten öffnen/.test(bt5) && !/2 min/i.test(bt5), 'Kopplung: Dauer aus dem Status (5 Minuten)');
ok(/Open pairing for 3 minutes/.test(state('btHTML', Object.assign({ bluetooth: { window: 180 } }, btOn))), 'Kopplung: andere Dauer, anderer Text');
const btNone = state('btHTML', Object.assign({ bluetooth: {} }, btOn));
ok(/Open pairing</.test(btNone) && !/minute/.test(btNone), 'Kopplung: Dauer unbekannt, keine Zahl erfunden');
ok(/Close pairing/.test(state('btHTML', Object.assign({ bluetooth: { open: true, window: 300 } }, btOn))), 'Kopplung offen: Knopf schließt');
const btOff = state('btHTML', { bluetooth: { window: 300 }, sys: { services: [{ group: 'bluetooth', process: 'btagent', enabled: false }] } });
ok(/Bluetooth is off/.test(btOff) && !/bt-toggle/.test(btOff), 'Bluetooth aus: Hinweis statt Kopplungsknopf');

// Dienste: Titel in beiden Sprachen, die englische Fassung vom Dienst ("titleEn")
const svcs = { sys: { services: [{ name: 'aplay', title: 'Bluetooth-Wiedergabe', titleEn: 'Bluetooth playback', enabled: true, failing: true }] } };
const prob = state('healthHTML', svcs);
ok(prob.includes('<span lang="en">Bluetooth playback</span><span lang="de">Bluetooth-Wiedergabe</span>'), 'ausfallender Dienst: Titel zweisprachig');
ok(/href="#\/system\/services" data-state="bad">.*Problems/.test(prob), 'ausfallender Dienst: Kachel „Probleme“ führt zu System > Dienste');
ok(!/Problems/.test(state('healthHTML', {})) && !/Keeps failing/.test(state('warnHTML', svcs)), 'ohne Ausfall keine Kachel; kein doppelter Hinweis oben');

// Erste Einrichtung: frische Installation, oder Standardpasswort ohne jede Verbindung; nicht, sobald verbunden
const fr = (s, c) => state('frWanted', s, c);
ok(fr({}, c => { c.setupDone = false; }) === true, 'erste Einrichtung: frische Installation');
ok(fr({ webDefaultPassword: true }) === true, 'erste Einrichtung: Standardpasswort, nichts verbunden');
ok(fr({ webDefaultPassword: true, esphome: { on: true, connected: true } }) === false, 'keine Einrichtung: Home Assistant verbunden');
ok(fr({ webDefaultPassword: true, ...svc({}) }) === false, 'keine Einrichtung: Music Assistant bereit');
ok(fr({}) === false, 'keine Einrichtung: eigenes Passwort, eingerichtet');

// Schieberegler: gefüllte Spur aus dem Wert (--p), auch in Chromium/WebKit
ok(H.run('rangeFill(35, 0, 100)') === 'style="--p:35%"' && H.run('rangeFill(0, -12, 12)') === 'style="--p:50%"' && H.run('rangeFill(undefined, -12, 12)') === 'style="--p:50%"' && H.run('rangeFill(120, 0, 100)') === 'style="--p:100%"', 'Regler: Füllung 35 %, Mitte bei 0 dB, begrenzt');
ok(/id="vol"[^>]*style="--p:42%"/.test(state('playToolsHTML', { volume: 42 })), 'Lautstärkeregler gezeichnet mit Füllung');
const fake = { value: '6', min: '-12', max: '12', style: { setProperty(k, v) { this[k] = v; } } };
H.fakeRange = fake; H.run('fillRange(this.fakeRange)');
ok(fake.style['--p'] === '75%', 'beim Ziehen: Füllung folgt dem Wert');

// Leuchtring: Anteil der 12 LEDs
const leds = v => (state('ringHTML', { volume: v }).match(/class="led on"/g) || []).length;
ok(leds(0) === 0 && leds(50) === 6 && leds(100) === 12, 'Leuchtring: 0, 6, 12 LEDs bei 0, 50, 100 %');

// Fremde Titel werden maskiert
const evil = '<img src=x onerror=alert(1)>';
const play = state('playHTML', { player: { kind: 'radio', name: evil, title: evil, state: 'playing' } });
ok(!play.includes('<img') && play.includes('&lt;img'), 'Titel des Players maskiert');
const play2 = state('playHTML', { sources: [{ name: 'spotify', title: evil, artist: evil, state: 'playing' }] });
ok(!play2.includes('<img'), 'Titel und Künstler einer Quelle maskiert');
const health = state('healthHTML', { update: { current: evil } });
ok(!health.includes('<img'), 'Version maskiert');

// Navigation nach Fähigkeiten
H.S = STATUS(); H.S.device.capabilities = []; H.run('S = this.S');
const items = H.run("partsOf('speaker').map(x => x[0])");
ok(H.run('SECTIONS.length') === 6, 'sechs Bereiche');
ok(!items.includes('ring') && !items.includes('buttons') && items.includes('sound'), 'ohne Leuchtring und Tasten: Teile ausgeblendet');
H.S.device.capabilities = ['ring', 'buttons']; H.run('S = this.S');
ok(H.run("partsOf('speaker').map(x => x[0]).join()") === 'sound,sounds,ring,buttons,output', 'mit Leuchtring und Tasten: alle Teile');
ok(H.run('ask("x")') instanceof Promise || typeof H.run('ask("x")').then === 'function', 'ask() liefert ein Versprechen');
H.run('ask("x").then(v => { this.asked = v; })');

(async () => {
  await new Promise(r => setImmediate(r));
  ok(H.asked === 'native', 'ohne <dialog>: Rückfrage des Browsers');

  // Ungespeichertes hält den Seitenwechsel auf
  for (const answer of [false, true]) {
    const B = load({ hash: '#/network', confirm: answer }); await B.flush();
    B.run('render(); markDirtyIds(["d-save"])');
    B.run('location.hash = "#/"; onHash()'); await B.flush();
    if (!answer) ok(B.run('route') === 'network' && B.run('dirtySavers.has("d-save")'), 'Wechsel abgelehnt: Seite und Änderung bleiben');
    else {
      ok(B.run('dirtySavers.size === 0 && location.hash === "#/"'), 'Wechsel bestätigt: Änderung verworfen, Ziel gesetzt');
      B.run('onHash()');
      ok(B.run('route') === '', 'Wechsel bestätigt: neuer Bereich offen');
    }
  }
  process.exit(fails ? 1 : 0);
})().catch(e => { console.error(e); process.exit(1); });
