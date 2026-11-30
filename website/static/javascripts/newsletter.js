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

// Remember the address for the thank-you page (layouts/_shortcodes/
// newsletter-inbox.html), in this tab only. It never leaves the browser.
const EMAIL_KEY = "da-newsletter-email";
for (const form of document.querySelectorAll("form[data-altcha-script]")) {
  form.addEventListener("submit", () => {
    try {
      sessionStorage.setItem(EMAIL_KEY, form.elements.email.value.trim());
    } catch {}
  });
}

// The thank-you page: a button that opens the address's webmail, searched for
// the confirmation mail where the provider allows it. Domains and links after
// Ghost's server/lib/get-inbox-links.ts, plus the big German providers.
const inbox = document.querySelector(".da-inbox");
if (inbox) {
  let email = "";
  try {
    email = sessionStorage.getItem(EMAIL_KEY) || "";
  } catch {}
  const sender = inbox.dataset.sender;
  const from = encodeURIComponent(sender);
  const providers = [
    {
      name: "Gmail",
      domains: ["gmail.com", "googlemail.com"],
      link: (to) =>
        `https://mail.google.com/mail/u/0/?authuser=${encodeURIComponent(to)}#search/from%3A(${from})+in%3Aanywhere+newer_than%3A1h`,
    },
    {
      name: "Outlook",
      domains: ["outlook.com", "outlook.de", "live.com", "live.de", "hotmail.com", "hotmail.de", "msn.com"],
      link: (to) => `https://outlook.live.com/mail/?login_hint=${encodeURIComponent(to)}`,
    },
    {
      name: "Yahoo Mail",
      domains: ["yahoo.com", "yahoo.de", "ymail.com"],
      link: () => `https://mail.yahoo.com/d/search/keyword=from:${from}`,
    },
    {
      name: "Proton Mail",
      domains: ["proton.me", "pm.me", "protonmail.com", "protonmail.ch"],
      link: () => `https://mail.proton.me/u/0/all-mail#from=${from}`,
    },
    { name: "iCloud Mail", domains: ["icloud.com", "me.com", "mac.com"], link: () => "https://www.icloud.com/mail" },
    { name: "GMX", domains: ["gmx.de", "gmx.net", "gmx.at", "gmx.ch"], link: () => "https://www.gmx.net/" },
    { name: "WEB.DE", domains: ["web.de"], link: () => "https://web.de/" },
    { name: "T-Online", domains: ["t-online.de"], link: () => "https://email.t-online.de/" },
    { name: "Posteo", domains: ["posteo.de", "posteo.net"], link: () => "https://posteo.de/webmail/" },
    { name: "mailbox.org", domains: ["mailbox.org"], link: () => "https://login.mailbox.org/" },
  ];
  const more = document.querySelector("#da-newsletter-more-email");
  if (more && email.includes("@")) more.value = email;
  // listmonk answers a submission without a list with an error page, so the
  // button waits for a ticked list.
  if (more) {
    const button = more.form.querySelector('button[type="submit"]');
    const update = () => {
      button.disabled = !more.form.querySelector('input[name="l"]:checked');
    };
    more.form.addEventListener("change", update);
    update();
  }
  if (email.includes("@")) {
    const sent = inbox.querySelector(".da-inbox__sent");
    sent.querySelector("strong").textContent = email;
    sent.hidden = false;
    const domain = email.split("@").pop().toLowerCase();
    const provider = providers.find((p) => p.domains.includes(domain));
    if (provider) {
      const a = document.createElement("a");
      a.href = provider.link(email);
      a.target = "_blank";
      a.rel = "noopener";
      a.textContent = inbox.dataset.label.replace("%s", provider.name);
      inbox.querySelector(".da-inbox__links").replaceChildren(a);
    }
  }
}
