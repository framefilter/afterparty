// Projektseite (docs/index.html): Sprache umschalten (EN/DE, gemerkt im Browser) und den Installationsbefehl kopieren.
// Ohne Skript zeigt die Seite Englisch (data-lang="en" im Dokument).
(function () {
  "use strict";
  var root = document.documentElement;
  function setLang(lang) {
    root.setAttribute("data-lang", lang);
    root.setAttribute("lang", lang);
    document.querySelectorAll(".lang button").forEach(function (b) {
      b.setAttribute("aria-pressed", String(b.getAttribute("data-lang") === lang));
    });
  }
  var saved = null;
  try { saved = localStorage.getItem("lang"); } catch (e) { /* ohne Speicher: Browsersprache */ }
  var lang = saved || ((navigator.language || "en").toLowerCase().indexOf("de") === 0 ? "de" : "en");
  document.addEventListener("DOMContentLoaded", function () {
    setLang(lang === "de" ? "de" : "en");
    document.querySelectorAll(".lang button").forEach(function (b) {
      b.addEventListener("click", function () {
        var l = b.getAttribute("data-lang");
        setLang(l);
        try { localStorage.setItem("lang", l); } catch (e) { /* nur für diesen Besuch */ }
      });
    });
    document.querySelectorAll(".copy-btn").forEach(function (b) {
      b.addEventListener("click", function () {
        var box = b.parentElement.querySelector(".cmd-box");
        if (!box || !navigator.clipboard) { return; }
        navigator.clipboard.writeText(box.textContent.trim()).then(function () {
          b.setAttribute("data-done", "");
          setTimeout(function () { b.removeAttribute("data-done"); }, 1500);
        });
      });
    });
  });
}());
