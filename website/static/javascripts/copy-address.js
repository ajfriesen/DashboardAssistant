/* "Copy address" buttons on Getting Started: a button with
   data-clipboard-text puts that text on the clipboard and says so for a
   moment. Loaded with defer, so the page is parsed by the time this runs. */
(function () {
  var buttons = document.querySelectorAll("button[data-clipboard-text]");
  Array.prototype.forEach.call(buttons, function (button) {
    button.addEventListener("click", function () {
      if (!navigator.clipboard) { return; }
      navigator.clipboard.writeText(button.dataset.clipboardText).then(function () {
        button.classList.add("da-btn--copied");
        setTimeout(function () { button.classList.remove("da-btn--copied"); }, 1500);
      });
    });
  });
})();
