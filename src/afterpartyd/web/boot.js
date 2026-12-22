'use strict';
// Runs in <head>, before the first paint: sets <html lang> (the stored choice, else the browser's language if it is
// German, else English); the EN/DE buttons (.lang button[data-lang]) switch it and keep the choice.
(function (w0) {
  var KEY = 'shrippen-lang', h = document.documentElement, lang = /^de\b/i.test(navigator.language || '') ? 'de' : 'en';
  try { var s = localStorage.getItem(KEY); if (s === 'de' || s === 'en') lang = s; } catch (e) { /* storage off */ }
  h.lang = lang;
  function mark() {
    [].forEach.call(document.querySelectorAll('.lang button[data-lang]'), function (b) { b.setAttribute('aria-pressed', String(b.getAttribute('data-lang') === h.lang)); });
  }
  document.addEventListener('click', function (e) {
    var b = e.target.closest && e.target.closest('.lang button[data-lang]');
    if (!b) return;
    h.lang = b.getAttribute('data-lang');
    try { localStorage.setItem(KEY, h.lang); } catch (x) { /* storage off */ }
    mark();
  });
  // Too old a browser (no fallback for these): a calm notice. lfMissing(w) lists what is absent; tests stub a feature.
  var missing = w0.lfMissing = function (w) {
    var E = w.Element, D = w.HTMLDialogElement, need = { 'CSS variables': w.CSS && w.CSS.supports && w.CSS.supports('--a', '0'), fetch: w.fetch,
      ResizeObserver: w.ResizeObserver, replaceChildren: E && E.prototype.replaceChildren, dialog: D && D.prototype.showModal };
    return Object.keys(need).filter(function (k) { return !need[k]; });
  };
  document.addEventListener('DOMContentLoaded', function () {
    var gone = missing(w0);
    mark();
    if (gone.length) document.body.insertAdjacentHTML('afterbegin', '<div class="oldbrowser" role="status" data-missing="' + gone.join(', ')
      + '"><span lang="en">This browser is too old for the speaker\'s page; some things may not work. Try a current browser.</span><span lang="de">Dieser Browser ist zu alt für die Seite des Lautsprechers; manches geht vielleicht nicht. Versuch es mit einem aktuellen Browser.</span></div>');
  });
})(window);
