'use strict';
// Anmeldeseite (eigene Datei: die Sicherheitsrichtlinie der Oberfläche erlaubt keine eingebetteten Skripte). Nach
// "Alle Einstellungen löschen" gibt es kein Passwort: dann zeigt sie stattdessen das Formular für ein neues (#np).
const f = document.getElementById('f'), err = document.getElementById('err'), np = document.getElementById('np');
const de = () => document.documentElement.lang === 'de';
const say = (el, j) => { el.textContent = (de() ? j.error : j.errorEn || j.error) || 'Error'; el.hidden = false; };
async function send(path, body, errEl, btn) {
  btn.disabled = true;
  try {
    const r = await fetch(path, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
    if (r.ok) { errEl.hidden = true; location.replace('/'); return true; }
    say(errEl, await r.json().catch(() => ({})));
    if (r.status === 428) { btn.disabled = false; return 428; }
  } catch (x) { errEl.textContent = String(x); errEl.hidden = false; }
  btn.disabled = false;
  return false;
}
f.addEventListener('submit', async e => {
  e.preventDefault();
  if (!await send('/api/login', { password: document.getElementById('pw').value }, err, document.getElementById('go'))) document.getElementById('pw').select();
});
np.addEventListener('submit', async e => {
  e.preventDefault();
  const a = document.getElementById('np1').value, b = document.getElementById('np2').value, ne = document.getElementById('np-err');
  if (a !== b) { say(ne, { errorEn: 'The two passwords differ.', error: 'Die beiden Passwörter sind verschieden.' }); return; }
  // 428: der Lautsprecher wartet eine Minute auf einen Tastendruck; so lange immer wieder fragen
  const go = document.getElementById('np-go'), end = Date.now() + 58000;
  let last;
  while ((last = await send('/api/first-password', { password: a }, ne, go)) === 428 && Date.now() < end) { go.disabled = true; await new Promise(r => setTimeout(r, 2000)); }
  go.disabled = false;
  if (last === 428) say(ne, { errorEn: 'Time is over. Send the password again, then press a button on the speaker.', error: 'Die Zeit ist um. Das Passwort noch einmal senden, dann eine Taste am Lautsprecher drücken.' });
});
fetch('/api/first-password').then(r => r.json()).then(j => {
  if (!j.open) return;
  f.hidden = true; np.hidden = false; document.getElementById('np1').focus();
}).catch(() => { /* alte Fassung oder offline: normale Anmeldung */ });
