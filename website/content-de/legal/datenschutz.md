---
title: Datenschutzerklärung
weight: 2
---

## Verantwortlicher {#controller}

Verantwortlicher im Sinne der Datenschutz-Grundverordnung (DSGVO) ist:

Andrej Friesen<br>
Rather Str. 5e<br>
52353 Düren<br>
Deutschland

E-Mail: andrej@dashboardassistant.org

## Überblick {#overview}

Es gibt auf dieser Website **kein Kontaktformular, keine Benutzerkonten und keine
Cookies**. Abgefragt wird nur Ihre E-Mail-Adresse, wenn Sie den [Newsletter](#newsletter)
abonnieren. Kaufen Sie eine Lizenz, geschieht das bei [Creem](#buying-a-license-through-creem);
ein Gerät mit Lizenzschlüssel prüft ihn bei meinem [Lizenzserver](#license-check). Es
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

## Reichweitenmessung: Umami {#audience-measurement-umami}

Zur Reichweitenmessung wird Umami eingesetzt, eine quelloffene Analysesoftware. Umami wird
**von mir selbst auf eigener Infrastruktur unter `analytics.ajfriesen.com` betrieben**.
Es handelt sich nicht um einen Dienst eines Dritten: die Daten verlassen meine
Infrastruktur nicht, es findet keine Übermittlung an Dritte und keine Übermittlung in
Drittländer statt, und es besteht kein Auftragsverarbeitungsverhältnis.

### Was gespeichert wird {#what-is-stored}

Pro Sitzung: Browser, Betriebssystem, Gerätetyp, Bildschirmauflösung, Spracheinstellung
sowie Land, Region und Stadt. Pro Seitenaufruf: aufgerufene Adresse, Seitentitel und
Referrer. Zusätzlich werden Kennzahlen zur Ladegeschwindigkeit erhoben (TTFB, FCP, LCP,
CLS, INP sowie Verweildauer).

Die Standortbestimmung erfolgt über eine **lokal auf dem Server vorgehaltene
GeoLite2-Datenbank**. Es wird dafür kein externer Dienst angefragt.

### Umgang mit Ihrer IP-Adresse {#how-your-ip-address-is-handled}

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

### Rechtsgrundlage und Widerspruch {#legal-basis-and-objection}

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

### Was verarbeitet wird {#what-is-processed}

Ihre E-Mail-Adresse, die abonnierte Liste sowie die Zeitpunkte von Anmeldung und
Bestätigung. Weitere Angaben sind nicht erforderlich.

### Double-Opt-in {#double-opt-in}

Nach dem Absenden erhalten Sie eine E-Mail mit einem Bestätigungslink. Erst wenn Sie ihn
aufrufen, ist das Abonnement aktiv. So kann niemand eine fremde Adresse eintragen.

### Schutz vor Missbrauch: ALTCHA {#abuse-protection-altcha}

Damit das Formular nicht automatisiert missbraucht wird, löst Ihr Browser beim Absenden
eine kleine Rechenaufgabe (ALTCHA, quelloffen, ebenfalls auf meinem Server). Das dafür
nötige Skript wird erst geladen, wenn Sie in das Formular klicken; dabei überträgt Ihr
Browser technisch bedingt Ihre IP-Adresse an meinen Server. Es werden keine Cookies gesetzt
und keine Dienste Dritter eingebunden.

### Rechtsgrundlage und Abmeldung {#legal-basis-and-unsubscribing}

Rechtsgrundlage ist Ihre Einwilligung (Art. 6 Abs. 1 lit. a DSGVO). Sie können sie jederzeit
mit Wirkung für die Zukunft widerrufen (Art. 7 Abs. 3 DSGVO), über den Abmeldelink in jeder
Newsletter-E-Mail oder per Nachricht an die oben genannte E-Mail-Adresse. Nach der Abmeldung
erhalten Sie keine Newsletter mehr; auf Wunsch lösche ich Ihre Adresse vollständig.

## Kauf einer Lizenz über Creem {#buying-a-license-through-creem}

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

## Lizenzprüfung {#license-check}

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

## Ihre Rechte {#your-rights}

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
