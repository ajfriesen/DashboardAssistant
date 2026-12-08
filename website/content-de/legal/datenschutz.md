---
title: Datenschutzerklärung
weight: 2
---

## Verantwortlicher

Verantwortlicher im Sinne der Datenschutz-Grundverordnung (DSGVO) ist:

Andrej Friesen<br>
Rather Str. 5e<br>
52353 Düren<br>
Deutschland

E-Mail: andrej@dashboardassistant.org

## Überblick {#uberblick}

Es gibt auf dieser Website **kein Kontaktformular, keine Benutzerkonten und keine
Cookies**. Abgefragt wird nur Ihre E-Mail-Adresse, wenn Sie den [Newsletter](#newsletter)
abonnieren. Kaufen Sie eine Lizenz, geschieht das bei [Creem](#kauf-einer-lizenz-uber-creem);
ein Gerät mit Lizenzschlüssel prüft ihn bei meinem [Lizenzserver](#lizenzprufung). Es
wird kein Profil über Sie gebildet.

Verarbeitet werden lediglich die Daten, die beim Abruf der Seite technisch anfallen, sowie
eine cookiefreie, pseudonymisierte Reichweitenmessung auf eigener Infrastruktur.
Beides ist nachfolgend beschrieben.

## Hosting: GitHub Pages {#hosting-github-pages}

Diese Website wird bei GitHub Pages gehostet, einem Dienst der GitHub, Inc., 88 Colin P.
Kelly Jr. Street, San Francisco, CA 94107, USA, einem Tochterunternehmen der Microsoft
Corporation.

Beim Abruf der Seite überträgt Ihr Browser technisch notwendige Daten an die Server von
GitHub, die dort in Server-Logfiles verarbeitet werden. Dazu gehören insbesondere:

- Ihre IP-Adresse
- Datum und Uhrzeit des Abrufs
- die abgerufene Seite bzw. Datei
- die zuvor besuchte Seite (Referrer)
- Browsertyp und Browserversion sowie das verwendete Betriebssystem

Diese Verarbeitung ist technisch erforderlich, um die Website ausliefern und ihre
Stabilität und Sicherheit gewährleisten zu können. Rechtsgrundlage ist Art. 6 Abs. 1 lit. f
DSGVO (berechtigtes Interesse am technisch fehlerfreien und sicheren Betrieb der Website).

Da GitHub Daten auch in den USA verarbeitet, findet eine Übermittlung in ein Drittland
statt. GitHub bzw. Microsoft ist unter dem EU-US Data Privacy Framework zertifiziert, das
die Europäische Kommission mit Angemessenheitsbeschluss vom 10. Juli 2023 als angemessenes
Schutzniveau anerkannt hat.

Weitere Informationen: [GitHub Privacy
Statement](https://docs.github.com/site-policy/privacy-policies/github-privacy-statement).

## Reichweitenmessung: Umami

Zur Reichweitenmessung wird Umami eingesetzt, eine quelloffene Analysesoftware. Umami wird
**von mir selbst auf eigener Infrastruktur unter `analytics.ajfriesen.com` betrieben**.
Es handelt sich nicht um einen Dienst eines Dritten: die Daten verlassen meine
Infrastruktur nicht, es findet keine Übermittlung an Dritte und keine Übermittlung in
Drittländer statt, und es besteht kein Auftragsverarbeitungsverhältnis.

### Was gespeichert wird

Pro Sitzung: Browser, Betriebssystem, Gerätetyp, Bildschirmauflösung, Spracheinstellung
sowie Land, Region und Stadt. Pro Seitenaufruf: aufgerufene Adresse, Seitentitel und
Referrer. Zusätzlich werden Kennzahlen zur Ladegeschwindigkeit erhoben (TTFB, FCP, LCP,
CLS, INP sowie Verweildauer).

Die Standortbestimmung erfolgt über eine **lokal auf dem Server vorgehaltene
GeoLite2-Datenbank**. Es wird dafür kein externer Dienst angefragt.

### Umgang mit Ihrer IP-Adresse

Ihre IP-Adresse wird **nicht gespeichert**; die Datenbank enthält kein Feld dafür. Sie
wird ausschließlich flüchtig während der Verarbeitung einer Anfrage verwendet, und zwar
für die Ermittlung des ungefähren Standorts und für die Bildung einer Sitzungskennung.

Die Sitzungskennung ist ein nicht umkehrbarer Hashwert (UUIDv5) aus Website-Kennung,
IP-Adresse, User-Agent, einem serverseitigen Geheimnis und einem rotierenden Salt. Der
Salt wechselt standardmäßig **monatlich**, sodass dieselbe Person nach dem Wechsel nicht
mehr wiedererkannt wird.

Es werden **keine Cookies gesetzt**, kein Fingerprinting betrieben und keine
websiteübergreifenden oder geräteübergreifenden Kennungen vergeben. Eine Sitzungsaufzeichnung
(„Session Replay") findet nicht statt.

> [!NOTE] Einordnung
> Die so erhobenen Daten sind **pseudonymisiert, nicht vollständig anonym**: solange der
> monatliche Salt gilt, ließe sich die Sitzungskennung theoretisch derselben Person
> zuordnen. Diese Verarbeitung wird deshalb hier als Verarbeitung personenbezogener
> Daten behandelt und nicht als anonyme Statistik ausgewiesen.

### Rechtsgrundlage und Widerspruch

Rechtsgrundlage ist Art. 6 Abs. 1 lit. f DSGVO (berechtigtes Interesse an einer
statistischen Auswertung der Nutzung zur Verbesserung des Angebots).

Auf Ihrem Endgerät werden keine Informationen gespeichert. Ausgelesen wird lediglich ein
etwaiges Abschaltkennzeichen (siehe unten), was zur Beachtung Ihres eigenen Widerspruchs
erforderlich ist; eine Einwilligung nach § 25 TDDG ist dafür nicht erforderlich.

**„Do Not Track" wird beachtet.** Wenn Ihr Browser das DNT-Signal sendet, findet auf dieser
Website keine Reichweitenmessung statt. Sie müssen dafür nichts weiter tun.

Unabhängig davon können Sie der Reichweitenmessung jederzeit widersprechen (Art. 21 DSGVO).
Die Einstellung wird lokal in Ihrem Browser gespeichert und gilt nur für dieses Gerät und
diesen Browser:

<div class="da-privacy-optout" data-lang="de">
Ohne JavaScript können Sie widersprechen, indem Sie in der Entwicklerkonsole Ihres Browsers
`localStorage.setItem('umami.disabled', '1')` ausführen.
</div>

Weitere Informationen: [Umami-Dokumentation](https://umami.is/docs) und der
[Quellcode von Umami](https://github.com/umami-software/umami).

## Newsletter {#newsletter}

Auf dieser Website können Sie einen Newsletter zu Dashboard Assistant abonnieren. Er wird
mit listmonk versendet, einer quelloffenen Software, die **ich selbst unter
`newsletter.andrejfriesen.com` betreibe**. Das Anmeldeformular sendet Ihre Angaben direkt
dorthin.

<!-- TODO vor Veröffentlichung: Falls die Newsletter-E-Mails über einen externen
Versanddienst (SMTP-Anbieter) verschickt werden, hier Anbieter, Sitz und
Auftragsverarbeitungsvertrag nennen. -->

### Was verarbeitet wird

Ihre E-Mail-Adresse, die abonnierte Liste sowie die Zeitpunkte von Anmeldung und
Bestätigung. Weitere Angaben sind nicht erforderlich.

### Double-Opt-in

Nach dem Absenden erhalten Sie eine E-Mail mit einem Bestätigungslink. Erst wenn Sie ihn
aufrufen, ist das Abonnement aktiv. So kann niemand eine fremde Adresse eintragen.

### Schutz vor Missbrauch: ALTCHA

Damit das Formular nicht automatisiert missbraucht wird, löst Ihr Browser beim Absenden
eine kleine Rechenaufgabe (ALTCHA, quelloffen, ebenfalls auf meinem Server). Das dafür
nötige Skript wird erst geladen, wenn Sie in das Formular klicken; dabei überträgt Ihr
Browser technisch bedingt Ihre IP-Adresse an meinen Server. Es werden keine Cookies gesetzt
und keine Dienste Dritter eingebunden.

### Rechtsgrundlage und Abmeldung

Rechtsgrundlage ist Ihre Einwilligung (Art. 6 Abs. 1 lit. a DSGVO). Sie können sie jederzeit
mit Wirkung für die Zukunft widerrufen (Art. 7 Abs. 3 DSGVO), über den Abmeldelink in jeder
Newsletter-E-Mail oder per Nachricht an die oben genannte E-Mail-Adresse. Nach der Abmeldung
erhalten Sie keine Newsletter mehr; auf Wunsch lösche ich Ihre Adresse vollständig.

## Kauf einer Lizenz über Creem {#kauf-einer-lizenz-uber-creem}

Lizenzen für Dashboard Assistant verkauft Creem (Armitage Technologies Ltd.) als
Verkäufer (Merchant of Record). Beim Kauf geben Sie Ihre Daten direkt bei Creem ein:
Name, E-Mail-Adresse, Land und Zahlungsdaten. Creem verarbeitet sie in eigener
Verantwortung für Zahlung, Rechnung und Steuer; es gilt die
[Datenschutzerklärung von Creem](https://www.creem.io/privacy).

Von Creem erhalte ich zu jedem Kauf Ihren Namen, Ihre E-Mail-Adresse, das gekaufte
Produkt und den Lizenzschlüssel, nicht aber Ihre Zahlungsdaten. Ich nutze sie, um die
Lizenz bereitzustellen und Ihre Anfragen zu beantworten. Rechtsgrundlage ist die
Erfüllung des Vertrags (Art. 6 Abs. 1 lit. b DSGVO). Ich lösche die Daten, wenn die
Lizenz endet und keine gesetzlichen Aufbewahrungspflichten mehr bestehen.

## Lizenzprüfung {#lizenzprufung}

Haben Sie auf einem Gerät mit Dashboard Assistant einen Lizenzschlüssel eingetragen,
fragt das Gerät einmal am Tag bei meinem Lizenzserver (`license.dashboardassistant.org`,
auf meinem eigenen Server in Deutschland) nach, ob der Schlüssel gültig ist. Ohne
Lizenzschlüssel nimmt das Gerät keinen Kontakt auf.

Übertragen werden der Lizenzschlüssel und ein Code für das Gerät. Der Code wird auf dem
Gerät aus dessen Kennung abgeleitet und lässt keinen Rückschluss auf sie zu; er
unterscheidet nur ein Gerät vom anderen. Technisch bedingt erreicht den Server außerdem
die IP-Adresse des Geräts.

Der Lizenzserver speichert eine Prüfsumme des Schlüssels (nicht den Schlüssel selbst),
den Code des Geräts und den Zeitpunkt der ersten Prüfung. Um die Lizenz zu prüfen und
auf die vereinbarte Zahl an Geräten zu begrenzen, gibt er den Schlüssel und den Code des
Geräts an Creem weiter. Die IP-Adresse wird in den Zugriffsprotokollen des Servers
höchstens 14 Tage gespeichert und dient nur der Abwehr von Missbrauch.

Rechtsgrundlage ist die Erfüllung des Lizenzvertrags (Art. 6 Abs. 1 lit. b DSGVO), für
die Zugriffsprotokolle mein berechtigtes Interesse an einem sicheren Betrieb (Art. 6
Abs. 1 lit. f DSGVO). Die Daten zu einem Gerät lösche ich, wenn die Lizenz endet oder
auf ein anderes Gerät übertragen wird.

## Ihre Rechte

Sie haben gegenüber dem Verantwortlichen die folgenden Rechte hinsichtlich der Sie
betreffenden personenbezogenen Daten:

- **Auskunft** (Art. 15 DSGVO)
- **Berichtigung** (Art. 16 DSGVO)
- **Löschung** (Art. 17 DSGVO)
- **Einschränkung der Verarbeitung** (Art. 18 DSGVO)
- **Datenübertragbarkeit** (Art. 20 DSGVO)
- **Widerspruch** gegen die Verarbeitung, die auf Art. 6 Abs. 1 lit. f DSGVO beruht
  (Art. 21 DSGVO)

Zur Ausübung dieser Rechte genügt eine formlose Nachricht an die oben genannte
E-Mail-Adresse.

Unabhängig davon steht Ihnen gemäß Art. 77 DSGVO ein Beschwerderecht bei einer
Datenschutz-Aufsichtsbehörde zu, insbesondere bei der Aufsichtsbehörde des Bundeslandes
Ihres Wohnsitzes oder des Sitzes des Verantwortlichen.

---

# Privacy Policy

The German text above is the legally binding version. The following is a translation
provided for convenience.

## Controller

The controller within the meaning of the General Data Protection Regulation (GDPR) is:

Andrej Friesen<br>
Rather Str. 5e<br>
52353 Düren<br>
Germany

Email: andrej@dashboardassistant.org

## Overview

There is **no contact form, no user accounts and no cookies** on this website. The only
data requested from you is your e-mail address, if you subscribe to the
[newsletter](#newsletter-en). If you buy a license, you do so at
[Creem](#buying-a-license-through-creem); a device with a license key checks it with my
[license server](#license-check-en). No profile is built about you.

The only processing that takes place is the data technically required to serve the page,
plus cookieless, pseudonymised audience measurement on my own infrastructure.
Both are described below.

## Hosting: GitHub Pages {#hosting-github-pages_1}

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

## Audience measurement: Umami

Umami, an open-source analytics tool, is used for audience measurement. Umami is **operated
by me, on my own infrastructure, at `analytics.ajfriesen.com`**. It is not a third-party
service: the data never leaves my infrastructure, nothing is passed to third parties, no
transfer to third countries takes place, and there is no data processing agreement because
there is no processor.

### What is stored

Per session: browser, operating system, device type, screen resolution, language setting,
and country, region and city. Per page view: the address requested, the page title and the
referrer. In addition, page performance metrics are collected (TTFB, FCP, LCP, CLS, INP
and time on page).

Location is determined using a **GeoLite2 database held locally on the server**. No
external service is queried for this.

### How your IP address is handled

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

### Legal basis and objection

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

## Newsletter {#newsletter-en}

You can subscribe to a newsletter about Dashboard Assistant on this website. It is sent
with listmonk, open-source software that **I operate myself at
`newsletter.andrejfriesen.com`**. The signup form sends your details straight there.

### What is processed

Your e-mail address, the list you subscribe to, and the times you signed up and confirmed.
Nothing else is required.

### Double opt-in

After you submit the form you get an e-mail with a confirmation link. The subscription only
becomes active once you open it, so nobody can sign up someone else's address.

### Abuse protection: ALTCHA

To keep the form from being abused by bots, your browser solves a small computational
puzzle when you submit it (ALTCHA, open source, also running on my server). The script for
it only loads once you click into the form; loading it technically transmits your IP
address to my server. No cookies are set and no third-party services are involved.

### Legal basis and unsubscribing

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

## License check {#license-check-en}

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

## Your rights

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
