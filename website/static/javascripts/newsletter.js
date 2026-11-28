// Newsletter signup (layouts/_partials/newsletter.html): load listmonk's
// ALTCHA captcha widget only once someone starts filling in the form, so that
// just viewing a page sends no request to the newsletter server.
for (const form of document.querySelectorAll("form[data-altcha-script]")) {
  form.addEventListener(
    "focusin",
    () => {
      if (document.querySelector("script[data-altcha]")) return;
      const script = document.createElement("script");
      script.src = form.dataset.altchaScript;
      script.dataset.altcha = "";
      document.head.append(script);
    },
    { once: true },
  );
}
