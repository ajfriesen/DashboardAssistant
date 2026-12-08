---
title: Dashboard Assistant unterstützen
sidebar:
  hide: true
---

Dashboard Assistant wird von einer einzelnen Person gebaut und gepflegt, öffentlich
einsehbar. Alles, was es heute kann, vom Flashen bis zum Dashboard an deiner Wand,
ist für den privaten Gebrauch kostenlos und bleibt es auch.

Einige Funktionen kosten viel Arbeit, beim Bauen und im Betrieb. Für sie brauchst du
eine **Lizenz**. Mit dem Kauf unterstützt du das Projekt: Er bezahlt die Arbeit und
schaltet diese Funktionen auf deinen Geräten frei.

[Lizenz holen&nbsp;→](#pricing)
[Was sie freischaltet](#what-a-license-unlocks)
{.da-buttons}

## Was eine Lizenz freischaltet {#what-a-license-unlocks}

- {{< icon "microphone" >}} **Den Sprachassistenten auf dem Gerät.** Ein Aktivierungswort
  auf dem Gerät selbst, deine Sprach-Pipeline aus Home Assistant und ein Avatar auf
  dem Bildschirm, während er zuhört und antwortet.
- {{< icon "sparkles" >}} **Jede lizenzierte Funktion, die noch kommt.** Eine Lizenz
  umfasst auch künftige lizenzierte Funktionen, ohne Aufpreis.

Ohne Lizenz funktioniert alles andere wie bisher: das Dashboard, das Flashen,
Updates, die Kopplung mit Home Assistant, Bildschirm und Helligkeit.

## Preise {#pricing}

<div class="da-pricing">
<div class="da-price">

### Jährlich {#yearly}

<p class="da-price__amount">{{< license "yearly" >}}<span> / Jahr</span></p>

- Alle lizenzierten Funktionen, auch künftige
- Bis zu {{< license "devices" >}} Geräte in einem Haushalt
- Verlängert sich jährlich, jederzeit kündbar

[Jährlich kaufen&nbsp;→]({{< license "checkoutYearly" >}})
{.da-buttons}

</div>
<div class="da-price">

### Dauerhaft {#lifetime}

<p class="da-price__amount">{{< license "lifetime" >}}<span> einmalig</span></p>

- Alle lizenzierten Funktionen, auch künftige
- Bis zu {{< license "devices" >}} Geräte in einem Haushalt
- Einmal zahlen, läuft nie ab

[Dauerhaft kaufen&nbsp;→]({{< license "checkoutLifetime" >}})
{.da-buttons}

</div>
</div>

Preise inklusive Mehrwertsteuer. Die Zahlung läuft über [Creem](https://www.creem.io/),
das die Lizenz als Wiederverkäufer verkauft und dir die Rechnung schickt. Du kannst
mit Karte, Apple Pay oder Google Pay zahlen, ohne Konto. Es gelten die
[Lizenzbedingungen](legal/terms.md).

## So funktioniert es {#how-it-works}

1. **Lizenz kaufen.** Dein Lizenzschlüssel kommt kurz darauf per E-Mail.
2. **Schlüssel eintragen** in der Dashboard-Assistant-Integration in Home Assistant.
3. **Fertig.** Das Gerät prüft den Schlüssel einmal am Tag beim Lizenzserver. Erreicht
   es den Server nicht, läuft es 30 Tage lang weiter.

Bei der Prüfung gehen nur der Schlüssel und ein anonymer Code für das Gerät an den
Server. Mehr dazu in der [Datenschutzerklärung](legal/datenschutz.md#lizenzprufung).

## Deine Lizenz verwalten {#managing-your-license}

- **Eine jährliche Lizenz kündigst du** im [Kundenportal]({{< license "portal" >}})
  von Creem, mit der E-Mail-Adresse, mit der du gekauft hast. Sie bleibt bis zum Ende
  des bezahlten Jahres aktiv.
- **Neues Gerät?** Eine Lizenz gilt für {{< license "devices" >}} Geräte gleichzeitig.
  Um sie auf ein anderes zu übertragen, schreib mir eine E-Mail, dann gebe ich einen
  Platz frei.
- **Fragen, eine Erstattung oder ein verlorener Schlüssel:** schreib an
  [{{< license "support" >}}](mailto:{{< license "support" >}}). Ich antworte
  innerhalb von drei Werktagen.

## Eine Lizenz ist gerade nicht drin? {#not-in-a-position-to-buy-a-license}

Völlig in Ordnung. Das hier hilft genauso:

- {{< icon "star" >}} **Gib dem [Repo](https://github.com/ajfriesen/DashboardAssistant) einen Stern**: das
  ist der günstigste und wirksamste Schub.
- {{< icon "speakerphone" >}} **Erzähl es weiter.** Zeig dein Setup, teil einen Screenshot, erwähne es in deiner
  Home-Assistant-Community.
- {{< icon "chat-alt-2" >}} **Melde Bugs.** Bug-Reports, Korrekturen an der Doku oder einfach ein Dankeschön in den
  [GitHub Discussions](https://github.com/ajfriesen/DashboardAssistant/discussions).

## Wohin das Geld fließt {#where-the-money-goes}

- **Test-Hardware.** Panels, Mini-PCs und Einplatinencomputer, auf denen entwickelt und
  getestet wird.
- **Hosting & CI.** Speicherplatz für die Images, die Build-Pipeline, die jedes Release
  ausliefert, und der Lizenzserver.
- **Zeit.** Die Stunden, um Bugs zu beheben, Updates und Wartung zu erledigen, Doku zu
  schreiben und das nächste Feature auszuliefern statt des nächsten Nebenprojekts.

Danke, dass du das Projekt am Leben hältst.
