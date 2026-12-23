'use strict';
// Anmeldeseite (eigene Datei: die Sicherheitsrichtlinie der Oberfläche erlaubt keine eingebetteten Skripte). Nach
// "Alle Einstellungen löschen" gibt es kein Passwort: dann zeigt sie stattdessen das Formular für ein neues (#np).
const f = document.getElementById('f'), err = document.getElementById('err'), np = document.getElementById('np');
const de = () => document.documentElement.lang === 'de';
const say = (el, j) => { el.textContent = (de() ? j.error : j.errorEn || j.error) || 'Error'; el.hidden = false; };
async function send(path, body, errEl, btn) {
  errEl.hidden = true; btn.disabled = true;
  try {
    const r = await fetch(path, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
    if (r.ok) { location.replace('/'); return true; }
    say(errEl, await r.json().catch(() => ({})));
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
  await send('/api/first-password', { password: a }, ne, document.getElementById('np-go'));
});
// Nach dem Löschen: erst ein kurzer Druck der Reset-Taste am Lautsprecher (Nachweis vor Ort), dann das Formular. Die Seite
// fragt alle 2 Sekunden nach, bis das Fenster offen ist.
let shown = false;
function firstPassword() {
  fetch('/api/first-password').then(r => r.json()).then(j => {
    if (!j.open) { if (shown) location.reload(); return; }
    shown = true; f.hidden = true; np.hidden = false;
    const wait = j.button && !(j.seconds > 0);
    document.getElementById('np-press').hidden = !wait;
    const fields = document.getElementById('np-fields'), was = fields.hidden;
    fields.hidden = wait;
    if (was && !wait) document.getElementById('np1').focus();
    setTimeout(firstPassword, 2000);
  }).catch(() => { /* alte Fassung oder offline: normale Anmeldung */ });
}
firstPassword();
