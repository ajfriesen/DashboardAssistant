// The kiosk's zoom: the browser's own page zoom, the one Ctrl +/- gives, so the
// viewport shrinks or grows with it and pages that size themselves to the
// viewport still fit the screen. ADR 0018.
//
// Zoom is per tab, not Chromium's default per site: the level is the device's,
// the same on every page, so it is set again on each navigation.

async function level() {
  const { percent } = await chrome.storage.local.get("percent");
  return percent || 100;
}

async function apply(tabId, percent) {
  await chrome.tabs.setZoomSettings(tabId, { mode: "automatic", scope: "per-tab" });
  await chrome.tabs.setZoom(tabId, percent / 100);
}

chrome.runtime.onMessage.addListener((msg) => {
  if (typeof msg?.zoom !== "number") return;
  chrome.storage.local
    .set({ percent: msg.zoom })
    .then(() => chrome.tabs.query({}))
    .then((tabs) => Promise.all(tabs.map((t) => apply(t.id, msg.zoom).catch(() => {}))));
});

// A per-tab zoom is reset when the tab navigates, so set it again on every new
// document in the top frame.
chrome.webNavigation.onCommitted.addListener((d) => {
  if (d.frameId !== 0) return;
  level().then((p) => apply(d.tabId, p).catch(() => {}));
});
