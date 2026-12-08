---
title: Privacy Policy
weight: 2
---

This is a translation for convenience. The [German version](/de/legal/datenschutz/) is legally binding.

## Controller {#controller}

The controller within the meaning of the General Data Protection Regulation (GDPR) is:

Andrej Friesen<br>
Rather Str. 5e<br>
52353 Düren<br>
Germany

Email: andrej@dashboardassistant.org

## Overview {#overview}

There is **no contact form, no user accounts and no cookies** on this website. The only
data requested from you is your e-mail address, if you subscribe to the
[newsletter](#newsletter). If you buy a license, you do so at
[Creem](#buying-a-license-through-creem); a device with a license key checks it with my
[license server](#license-check). No profile is built about you.

The only processing that takes place is the data technically required to serve the page,
plus cookieless, pseudonymised audience measurement on my own infrastructure.
Both are described below.

## Hosting: GitHub Pages {#hosting-github-pages}

This website is hosted on GitHub Pages, a service of GitHub, Inc., 88 Colin P. Kelly Jr.
Street, San Francisco, CA 94107, USA, a subsidiary of Microsoft Corporation.

When you access the site, your browser transmits technically necessary data to GitHub's
servers, where it is processed in server log files. This includes in particular:

- your IP address
- the date and time of the request
- the page or file requested
- the previously visited page (referrer)
- browser type and version, and the operating system used

This processing is technically necessary in order to deliver the website and to ensure its
stability and security. The legal basis is Art. 6(1)(f) GDPR (legitimate interest in the
technically correct and secure operation of the website).

Because GitHub also processes data in the USA, a transfer to a third country takes place.
GitHub / Microsoft is certified under the EU-US Data Privacy Framework, which the European
Commission recognised as providing an adequate level of protection in its adequacy
decision of 10 July 2023.

Further information: [GitHub Privacy
Statement](https://docs.github.com/site-policy/privacy-policies/github-privacy-statement).

## Audience measurement: Umami {#audience-measurement-umami}

Umami, an open-source analytics tool, is used for audience measurement. Umami is **operated
by me, on my own infrastructure, at `analytics.ajfriesen.com`**. It is not a third-party
service: the data never leaves my infrastructure, nothing is passed to third parties, no
transfer to third countries takes place, and there is no data processing agreement because
there is no processor.

### What is stored {#what-is-stored}

Per session: browser, operating system, device type, screen resolution, language setting,
and country, region and city. Per page view: the address requested, the page title and the
referrer. In addition, page performance metrics are collected (TTFB, FCP, LCP, CLS, INP
and time on page).

Location is determined using a **GeoLite2 database held locally on the server**. No
external service is queried for this.

### How your IP address is handled {#how-your-ip-address-is-handled}

Your IP address is **not stored** — the database has no field for it. It is used only
transiently while a request is being processed: to determine the approximate location, and
to derive a session identifier.

The session identifier is a non-reversible hash (UUIDv5) of the website ID, the IP address,
the user agent, a server-side secret and a rotating salt. By default the salt rotates
**monthly**, so the same person is no longer recognised once it changes.

**No cookies are set**, no fingerprinting is performed, and no cross-site or cross-device
identifiers are assigned. No session replay takes place.

> [!NOTE] How this should be read
> The data collected this way is **pseudonymised, not fully anonymous**: while a given
> month's salt is in force, the session identifier could in principle be attributed to
> the same person. This processing is therefore treated here as processing of personal
> data, rather than presented as anonymous statistics.

### Legal basis and objection {#legal-basis-and-objection}

The legal basis is Art. 6(1)(f) GDPR (legitimate interest in statistical analysis of usage
in order to improve the site).

No information is stored on your device. The only thing read from it is an opt-out flag, if
one is present (see below), which is necessary in order to honour your own objection; no
consent under § 25 TDDG is required for that.

**"Do Not Track" is honoured.** If your browser sends the DNT signal, no audience
measurement takes place on this site. You need do nothing further.

Independently of that, you may object to audience measurement at any time (Art. 21 GDPR).
The setting is stored locally in your browser and applies only to this device and this
browser:

<div class="da-privacy-optout" data-lang="en">
Without JavaScript, you can object by running
`localStorage.setItem('umami.disabled', '1')` in your browser's developer console.
</div>

Further information: [Umami documentation](https://umami.is/docs) and the
[Umami source code](https://github.com/umami-software/umami).

## Newsletter {#newsletter}

You can subscribe to a newsletter about Dashboard Assistant on this website. It is sent
with listmonk, open-source software that **I operate myself at
`newsletter.andrejfriesen.com`**. The signup form sends your details straight there.

### What is processed {#what-is-processed}

Your e-mail address, the list you subscribe to, and the times you signed up and confirmed.
Nothing else is required.

### Double opt-in {#double-opt-in}

After you submit the form you get an e-mail with a confirmation link. The subscription only
becomes active once you open it, so nobody can sign up someone else's address.

### Abuse protection: ALTCHA {#abuse-protection-altcha}

To keep the form from being abused by bots, your browser solves a small computational
puzzle when you submit it (ALTCHA, open source, also running on my server). The script for
it only loads once you click into the form; loading it technically transmits your IP
address to my server. No cookies are set and no third-party services are involved.

### Legal basis and unsubscribing {#legal-basis-and-unsubscribing}

The legal basis is your consent (Art. 6(1)(a) GDPR). You can withdraw it at any time with
effect for the future (Art. 7(3) GDPR), using the unsubscribe link in every newsletter
e-mail or by writing to the e-mail address above. After you unsubscribe you receive no
more newsletters; on request I delete your address completely.

## Buying a license through Creem {#buying-a-license-through-creem}

Licenses for Dashboard Assistant are sold by Creem (Armitage Technologies Ltd.) as the
seller (merchant of record). When you buy, you enter your data directly at Creem: name,
e-mail address, country and payment details. Creem processes them as an independent
controller for payment, invoicing and tax; [Creem's privacy policy](https://www.creem.io/privacy)
applies.

For each purchase, Creem passes me your name, e-mail address, the product bought and the
license key, but not your payment details. I use them to provide the license and to
answer your requests. The legal basis is performance of the contract (Art. 6(1)(b) GDPR).
I delete the data when the license ends and no statutory retention obligations remain.

## License check {#license-check}

If you have entered a license key on a device running Dashboard Assistant, the device
asks my license server (`license.dashboardassistant.org`, on my own server in Germany)
once a day whether the key is valid. Without a license key, the device makes no contact.

What is sent is the license key and a code for the device. The code is derived on the
device from its identifier and cannot be traced back to it; it only tells one device from
another. For technical reasons, the device's IP address also reaches the server.

The license server stores a checksum of the key (not the key itself), the device's code
and the time of the first check. To check the license and limit it to the agreed number
of devices, it passes the key and the device's code to Creem. The IP address is kept in
the server's access logs for at most 14 days, only to fend off abuse.

The legal basis is performance of the license agreement (Art. 6(1)(b) GDPR), and for the
access logs my legitimate interest in secure operation (Art. 6(1)(f) GDPR). I delete the
data about a device when the license ends or is moved to another device.

## Your rights {#your-rights}

You have the following rights vis-à-vis the controller regarding your personal data:

- **Access** (Art. 15 GDPR)
- **Rectification** (Art. 16 GDPR)
- **Erasure** (Art. 17 GDPR)
- **Restriction of processing** (Art. 18 GDPR)
- **Data portability** (Art. 20 GDPR)
- **Objection** to processing based on Art. 6(1)(f) GDPR (Art. 21 GDPR)

An informal message to the email address given above is sufficient to exercise these
rights.

Irrespective of this, you have the right under Art. 77 GDPR to lodge a complaint with a
data protection supervisory authority, in particular in the member state of your
residence or of the controller's establishment.
