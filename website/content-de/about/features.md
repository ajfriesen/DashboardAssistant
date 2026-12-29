---
title: Funktionen
weight: 1
---

**Der Kiosk**

- Chromium im Vollbild, fest auf dein Home-Assistant-Dashboard eingestellt.
- Mehrere Dashboard-URLs oder beliebige Websites einrichten und zwischen ihnen wechseln (von HA aus oder am Bildschirm).
- Das Display per Berührung aufwecken.
- Bildschirmschoner nach einer Weile ohne Berührung (standardmäßig 10 Minuten):
  eine wandernde Uhr mit oder ohne Wetter, das hüpfende Logo oder, mit einer Lizenz, Fotos aus
  [Immich](use-cases.md#immich). Tippen oder vom unteren Rand nach oben wischen
  beendet ihn.
  Er kann das Panel dimmen, solange er läuft.
  Wähle unter **Bildschirmschoner-Stil** den Eintrag `weather`, um die aktuelle
  Temperatur und die Wetterlage zu sehen. Die Integration nutzt `weather.forecast_home`
  oder die erste verfügbare Wetterentität in alphabetischer Reihenfolge der
  Entitäts-IDs. Bleiben die Daten drei Minuten lang aus, siehst du nur noch
  Uhrzeit und Datum.
- Bildschirmtastatur für Textfelder auf Geräten, die nur einen Touchscreen haben. (Experimentell)
- Automatische Anmeldung mit einem langlebigen HA-Token – kein Durchtippen durch den Anmeldebildschirm.

**Bluetooth-Proxy** – das Gerät bringt das Bluetooth von Home Assistant in seinen Raum. Siehe [Bluetooth-Proxy](use-cases.md#bluetooth).

**Multiroom-Audio** – siehe [Multiroom-Audio](use-cases.md#audio).

- Das Dashboard ist auch ein Lautsprecher: Ein eingebauter [Sendspin](https://www.sendspin-audio.com/)-Player
  spielt synchron in einer Gruppe mit deinen anderen Lautsprechern.
- Music Assistant gibt den Ton an. Als Home-Assistant-Add-on installiert, bekommt es
  automatisch eine Seite auf dem Dashboard – bereits angemeldet, weil Ingress die
  Home-Assistant-Identität des Geräts weiterreicht.
- Der Ton verlässt nie dein Netzwerk, und nirgends auf dem Weg gibt es ein Cloud-Konto.

**Sprachassistent**

- Sag „Okay Nabu“, „Hey Jarvis“ oder „Alexa“, oder tippe auf das Mikrofon in der
  Leiste, und Assist aus Home Assistant antwortet über den Lautsprecher des Geräts.
- Während er zuhört, nachdenkt und antwortet, füllt ein freundliches Gesicht aus dem
  Dashboard-Assistant-Logo den Bildschirm. Tippe darauf, wenn du fertig gesprochen hast.
- Das Aktivierungswort erkennt das Gerät selbst. Bis dahin verlässt nichts das
  Gerät, und das Mikrofon erreicht Home Assistant nur über die verschlüsselte
  Verbindung des Geräts.
- Aus, bis du ihn in Home Assistant einschaltest, und er braucht ein Mikrofon.

**Gegensprechanlage** – siehe [Gegensprechanlage](use-cases.md#intercom). Noch nicht veröffentlicht.

- Mit einer Lizenz ist das Gerät die Innenstation einer SIP-Türsprechanlage,
  etwa einer Türstation an einer Fritz!Box: Ein Klingeln weckt den Bildschirm,
  und du nimmst an, sprichst und öffnest die Tür, am Gerät oder aus Home Assistant.
- Das Mikrofon ist nur während eines Gesprächs an, und nur deine
  Registrierungsstelle kann das Gerät anrufen.

**Remotedesktop** – siehe [Remotedesktop](use-cases.md#remote-access).

- Schalte von Home Assistant aus den Remotedesktop ein, um das Dashboard von deinem
  Computer aus zu bedienen, zum Beispiel um dich bei Google Kalender anzumelden.
- Nur verschlüsselt, mit einem neuen Passwort für jede Sitzung. Er schließt sich nach
  einer Zeitspanne von selbst, und solange er läuft, zeigt der Bildschirm eine Markierung.

**Steuerung aus Home Assistant** – siehe die [Entitäten-Referenz](#home-assistant-integration).

**Bleibt am Leben**

- Atomare OS-Updates, die in Home Assistant als `update`-Entität erscheinen.
- Wiederherstellung eingebaut: Wenn ein Update Ärger macht, rollst du mit einem Button
  in Home Assistant auf die vorherige Generation zurück – nicht am Touchscreen, und
  geschützt durch das Geräte-Token ([Wiederherstellung](use-cases.md#recovery)). (Der automatische Rollback nach einem fehlgeschlagenen Start ist noch nicht eingeschaltet,
  obwohl inzwischen jedes Image über systemd-boot startet, das ihn bereitstellt.)

**Einrichtung ohne Handarbeit**

- Am Ethernet richtet sich ein Gerät ganz ohne Eingabe ein: Es geht online, und
  Home Assistant entdeckt es von dort aus.
- Im WLAN bringt eine kleine YAML-Seed-Datei mit den Zugangsdaten, abgelegt auf einem
  USB-Stick oder der Boot-Partition, das Gerät online, noch bevor es zum ersten Mal startet –
  ganz ohne Bildschirm. Alles Weitere richtet Home Assistant bei der Kopplung ein.
- Nichts auf dem Bildschirm des Geräts ändert seine Konfiguration. Die Leiste enthält
  nur die Navigation und die Tastatur, und die ⓘ-Ansicht ist schreibgeschützt. Die
  Wiederherstellung (Rollback, Werksreset) läuft über Home Assistant.

## Home-Assistant-Integration {#home-assistant-integration}

Installiere die offizielle **Dashboard Assistant**-Integration
([aus dem Marketplace](../getting-started.md#integration)), und Home Assistant entdeckt das Gerät
über mDNS. Ein Gerät, das noch nicht hinzugefügt wurde,
übergibt sein API-Token automatisch – es gibt also nichts einzutippen und nichts am
Gerät zu drücken. Es erscheint als ein einzelnes Gerät mit diesen Entitäten:

![Das Gerät Dashboard Assistant in Home Assistant, mit seinen Steuerungs-, Sensor-, Konfigurations- und Diagnose-Entitäten](/img/screenshots/de/ha-device.png)

### Steuerung {#controls}

| Entität | Typ | Was sie tut |
|---|---|---|
| Display | `light` | Das Panel ein-/ausschalten (DPMS) und die Helligkeit einstellen |
| Zoom | `number` | Browser-Zoom, 25–400 % |
| Dunkler Modus | `switch` | Das Home-Assistant-Frontend zwischen dunkel und hell umschalten |
| Drehung | `select` | Das Display um 0 / 90 / 180 / 270° drehen |
| Tastenleiste | `switch` | Die untere Leiste ein- oder ausblenden. Ausgeblendet bekommt das Dashboard den ganzen Bildschirm, und die Bildschirmtastatur lässt sich nicht öffnen |
| Bildschirmschoner | `switch` | Den Bildschirmschoner jetzt zeigen oder beenden. Schaltet sich nach der Leerlaufzeit auch von selbst ein und beim Tippen wieder aus |
| Bildschirmschoner-Stil | `select` | Welcher Bildschirmschoner gezeigt wird (Uhr, Wetter, Logo) |
| Bildschirmschoner-Wartezeit | `number` | Minuten ohne Berührung, bis der Bildschirmschoner startet, 0–240; 0 schaltet den Leerlauf-Auslöser ab |
| Bildschirmschoner-Helligkeit | `number` | Helligkeit des Panels, solange der Bildschirmschoner läuft, 0–100 %; 0 (der Standard) lässt die Helligkeit, wie sie ist |
| Screenshot | `button` + `image` | Die aktuelle Webansicht auf Abruf aufnehmen; die neueste Aufnahme erscheint als Bild, das du zum Vergrößern anklicken kannst |
| Seite | `select` | Zu einer deiner Seiten springen (die Liste bearbeitest du unter **Konfigurieren**, siehe [Home-Assistant-Integration](../getting-started.md#pages)) |
| Nächste Seite / Vorherige Seite | `button` | Durch die Dashboard-URLs blättern |
| Seite neu laden | `button` | Die aktuelle Seite neu laden, zum Beispiel nachdem du ein Dashboard bearbeitet hast. Passiert von selbst, wenn der Home-Assistant-Benutzer des Geräts Administrator wird oder es nicht mehr ist, damit die Admin-Bereiche erscheinen oder verschwinden |
| Audioausgabe | `select` | Auf welcher Ausgabe das Gerät spielt (HDMI, Kopfhörerbuchse, ein USB-Lautsprecher): Sendspin und Ton vom Dashboard gleichermaßen. Nur bei Builds mit Audio-Stack |
| Audioeingang | `select` | Von welchem Mikrofon das Gerät aufnimmt (ein USB-Mikrofon, eine Freisprecheinrichtung), für einen Sprachassistenten. Nicht verfügbar, bis eines eingesteckt ist. Nur bei Builds mit Audio-Stack |
| Bluetooth-Proxy | `switch` | Das Gerät zu einem weiteren Bluetooth-Adapter von Home Assistant machen; trägt ein `adapter`-Attribut. Aus, bis er eingeschaltet wird – siehe [Bluetooth-Proxy](use-cases.md#bluetooth) |
| Sendspin-Player | `switch` | Den Multiroom-Audio-Player des Geräts ein-/ausschalten; trägt ein `status`-Attribut. Nur bei Builds mit Audio-Stack |
| Sprachassistent | `switch` | Den Sprachassistenten ein-/ausschalten. Aus, bis er eingeschaltet wird. Nur bei Builds mit Audio-Stack |
| Assist satellite | `assist_satellite` | Das Gerät in Assist von Home Assistant: sein Zustand (wartet, hört zu, verarbeitet, antwortet) und das Aktivierungswort, auf das es hört (Okay Nabu, Hey Jarvis, Alexa) |
| Assistent / Erkennung, wann du fertig gesprochen hast | `select` | Welche Assist-Pipeline antwortet und wie lange eine Pause eine Anfrage beendet: die eigenen Einstellungen von Home Assistant für einen Sprachsatelliten |
| Empfindlichkeit des Aktivierungsworts | `select` | Etwas, mäßig oder sehr empfindlich: empfindlicher erkennt das Aktivierungswort leichter und wacht öfter versehentlich auf |
| Remotedesktop | `switch` | Den Remotedesktop (VNC) starten oder stoppen. Solange er läuft, tragen die Attribute die Adresse, den Benutzernamen, das Passwort dieser Sitzung und den Zeitpunkt, zu dem er sich schließt |
| Remotedesktop-Zeitlimit | `number` | Minuten, bis der Remotedesktop sich selbst ausschaltet, 0–240; bei 0 bleibt er an, bis du ihn ausschaltest |
| Ladestart / Ladestopp | `number` | Akkustand in Prozent, unter dem das Laden beginnt und bei dem es aufhört, für ein Gerät, das immer am Strom hängt. Zeigt, was der Akku tatsächlich übernommen hat, und folgt einer Änderung im BIOS. Nur, wenn der Akku das unterstützt (zum Beispiel Laptops und Tablets von ThinkPad, Dell und ASUS); manche haben nur einen Stopp-Wert |
| Neu starten / Herunterfahren | `button` | Das Gerät neu starten oder herunterfahren |
| Rollback | `button` | Die vorherige System-Generation starten. Wird abgelehnt, wenn es nur eine gibt |
| Werksreset | `button` | Die Kopplung, die Einstellungen und das WLAN vergessen, neu starten und den Eintrag entfernen. Siehe [Wiederherstellung](use-cases.md#recovery) |
| Systemupdate | `update` | Installierte Version gegenüber dem neuesten Release, mit Installation per Fingertipp |

### Sensoren {#sensors}

| Entität | Typ | Hinweise |
|---|---|---|
| Akku / Akku lädt | `sensor` / `binary_sensor` | Nur wenn das Gerät einen Akku hat |
| Temperatur | `sensor` | CPU-/Board-Temperatur, wenn es einen Temperatursensor gibt |
| CPU-Auslastung | `sensor` | |
| Arbeitsspeicher gesamt / belegt | `sensor` | |
| Speicherplatz gesamt / belegt | `sensor` | |
| Generationen | `sensor` | Anzahl der startbaren NixOS-Generationen |
| Letzte Berührung | `sensor` | Für Anwesenheits- und Leerlauf-Automationen |
| Hostname | `sensor` | Geräteinfo / Diagnose |
| IP-Adresse | `sensor` | Geräteinfo / Diagnose |
| Betriebszeit | `sensor` | Geräteinfo / Diagnose |
| Modell | `sensor` | Geräteinfo / Diagnose |
| Seriennummer | `sensor` | Geräteinfo / Diagnose |
