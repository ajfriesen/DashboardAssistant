// Words for the on-screen pages. The daemon serves this as /i18n.js with
// `const STRINGS = <web/i18n.json>;` in front (handleI18nScript).
//
// The language is the device's: Home Assistant sets it, the kiosk starts
// Chromium in it, and Chromium reports it as navigator.language. A page may
// also offer a switch (the waiting screen does, because a fresh device has no
// language from Home Assistant yet). The choice only changes how these pages
// read, and it configures nothing on the device (ADR 0001). It is kept for the
// browser session: the page's own reloads keep it, and the kiosk relaunch that a
// language set from Home Assistant causes ends it, so that language wins.
//
// Markup:  data-i18n="key"       sets the text
//          data-i18n-html="key"  sets the HTML (the table's own markup only)
//          data-i18n-aria="key"  sets aria-label
//          data-i18n-alt="key"   sets alt
// Script:  t("key", {name: "…"}) for text a page builds itself, and
//          addEventListener("i18n-change", …) to build it again on a switch.
(function () {
  const STORE = "dashboard-assistant-language";

  function initial() {
    try {
      const saved = sessionStorage.getItem(STORE);
      if (saved && STRINGS[saved]) return saved;
    } catch (_) {}
    const device = (navigator.language || "en").slice(0, 2).toLowerCase();
    return STRINGS[device] ? device : "en";
  }

  let lang = initial();

  function t(key, vars) {
    let text = (STRINGS[lang] || {})[key] ?? STRINGS.en[key] ?? key;
    for (const [name, value] of Object.entries(vars || {})) {
      text = text.split("{" + name + "}").join(value);
    }
    return text;
  }

  function apply() {
    document.documentElement.lang = lang;
    for (const el of document.querySelectorAll("[data-i18n]")) el.textContent = t(el.dataset.i18n);
    for (const el of document.querySelectorAll("[data-i18n-html]")) el.innerHTML = t(el.dataset.i18nHtml);
    for (const el of document.querySelectorAll("[data-i18n-aria]")) el.setAttribute("aria-label", t(el.dataset.i18nAria));
    for (const el of document.querySelectorAll("[data-i18n-alt]")) el.alt = t(el.dataset.i18nAlt);
  }

  function choose(next) {
    if (!STRINGS[next] || next === lang) return;
    lang = next;
    try { sessionStorage.setItem(STORE, next); } catch (_) {}
    apply();
    document.dispatchEvent(new Event("i18n-change"));
  }

  window.t = t;
  window.i18n = { languages: Object.keys(STRINGS), get lang() { return lang; }, choose };
  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", apply);
  else apply();
})();
