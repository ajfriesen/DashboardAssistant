// Passes a zoom level from the page to the worker. The zoom agent posts it to
// the page over CDP (cdpZoom in kiosk.nix), because the worker stops when idle
// and only an extension event, such as this message, starts it again.
addEventListener("message", (e) => {
  if (e.source !== window || e.data?.type !== "dashboard-assistant-zoom") return;
  chrome.runtime.sendMessage({ zoom: e.data.percent });
});
