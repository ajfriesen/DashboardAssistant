// Touch on a screen saver. The saver is its own browser window (ADR 0022), so
// every touch on it lands here and none reaches the dashboard underneath.
//
//   tap, or a swipe up starting in the bottom 15 %   back to the dashboard
//   swipe left / right                               "saver-next" / "saver-previous"
//                                                    events, for a saver that pages
//                                                    (photos); the rest ignore them
//
// A key or a mouse click is a tap. The daemon only counts touches as activity
// while a saver shows; stopping it is this page's call.
(function () {
  const EDGE = 0.15; // bottom share of the screen a swipe up must start in
  const TAP = 24; // px a finger may move and still tap

  let down = null;
  let stopping = false;

  function stop() {
    if (stopping) return;
    stopping = true;
    // A refused request (the agent restarting, say) leaves the saver up, and
    // the next tap asks again.
    fetch("/api/screensaver/stop", { method: "POST" })
      .then((r) => { if (!r.ok) stopping = false; })
      .catch(() => { stopping = false; });
  }

  document.documentElement.style.touchAction = "none";
  addEventListener("pointerdown", (e) => { down = { x: e.clientX, y: e.clientY }; });
  addEventListener("pointercancel", () => { down = null; });
  addEventListener("pointerup", (e) => {
    if (!down) return;
    const from = down;
    down = null;
    const dx = e.clientX - from.x;
    const dy = e.clientY - from.y;
    if (Math.hypot(dx, dy) < TAP) return stop();
    if (Math.abs(dx) > Math.abs(dy)) {
      dispatchEvent(new Event(dx < 0 ? "saver-next" : "saver-previous"));
    } else if (dy < 0 && from.y > innerHeight * (1 - EDGE)) {
      stop();
    }
  });
  addEventListener("keydown", stop);
  addEventListener("contextmenu", (e) => e.preventDefault());

  // Fade in from black: Sway can't fade one window into another.
  const style = document.createElement("style");
  style.textContent = "html{background:#000}body{animation:da-saver-in .4s ease-out}@keyframes da-saver-in{from{opacity:0}}";
  document.head.appendChild(style);
})();
