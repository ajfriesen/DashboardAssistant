---
title: Anwendungsfälle
weight: 2
---

Sobald es provisioniert ist, startet das Gerät direkt in dein Home-Assistant-Dashboard
und bleibt dort. Im Alltag steuerst du es an zwei Stellen: **am Bildschirm selbst**
und **aus Home Assistant** über die native Integration.

## Am Gerät {#on-the-device}

Eine kleine Leiste gibt dir Touch-Bedienelemente, ohne den Kiosk zu verlassen:

- **Nächste / Vorherige Seite** – blättert durch deine eingerichteten Dashboard-URLs.
- **⌨ Tastatur** – blendet die Bildschirmtastatur für Textfelder ein oder aus, auf
  Geräten, die nur einen Touchscreen haben *(experimentell)*.
- **Aufwecken per Berührung** – ein Tippen auf den Bildschirm weckt das Display, wenn
  es geschlafen hat.

Schalte in Home Assistant den Schalter **Tastenleiste** aus, um die Leiste
auszublenden und dem Dashboard den ganzen Bildschirm zu geben. Ihre Knöpfe
verschwinden mit ihr, die Bildschirmtastatur lässt sich dann also nicht öffnen.

## Aus Home Assistant {#from-home-assistant}

Installiere die **Dashboard Assistant**-Integration
([aus dem Marketplace](../getting-started.md#integration)), und Home Assistant entdeckt das Gerät über mDNS
als ein einzelnes Gerät und koppelt sich selbst. Ein Gerät, das noch nicht hinzugefügt
wurde, übergibt sein API-Token automatisch – es gibt also nichts einzutippen. Danach
kannst du:

- Das **Display** ein-/ausschalten und die **Helligkeit** einstellen.
- Den **Zoom** anpassen und den **Dunkler Modus** umschalten.
- Die **Leiste** ein- oder ausblenden.
- Das Display um 0, 90, 180 oder 270° **drehen**.
- Den **Bildschirmschoner** jetzt zeigen, seinen Stil wählen oder einstellen, wie lange
  das Panel ohne Berührung wartet, bevor er startet (standardmäßig 10 Minuten; 0
  schaltet ihn ab). Ein Tippen beendet ihn. Gib ihm eine eigene **Helligkeit**, um
  das Panel zu dimmen, solange er läuft – siehe [Bildschirmschoner dimmen](#dimming-the-screen-saver),
  oder lass ihn deine Fotos zeigen – siehe [Fotos aus Immich](#immich).
- Auf Abruf einen **Screenshot** der aktuellen Ansicht aufnehmen.
- Die aktive **Seite** wechseln und unter **Konfigurieren** auf der Karte der Integration
  das Dashboard und die Seiten (beliebige Websites) auswählen.
- Den **Sendspin-Player** ein- oder ausschalten – siehe [Multiroom-Audio](#audio).
- Den **Bluetooth-Proxy** ein- oder ausschalten – siehe [Bluetooth-Proxy](#bluetooth).
- Das Gerät **neu starten** oder **herunterfahren**.
- Ein **OS-Update** installieren, wenn eines verfügbar ist.

Außerdem meldet es Sensoren – CPU, Arbeitsspeicher, Speicherplatz, Temperatur,
Laufzeit, Akku (falls vorhanden) und Leerlaufzeit –, sodass du Automationen bauen
kannst (zum Beispiel das Panel nachts dimmen oder bei Bewegung aufwecken).

Die vollständige Liste der Entitäten findest du in der Referenz zur
[Home-Assistant-Integration](features.md#home-assistant-integration).

### Bildschirmschoner dimmen {#dimming-the-screen-saver}

**Bildschirmschoner-Helligkeit** legt fest, wie hell das Panel ist, solange der
Bildschirmschoner läuft. Das Gerät regelt das Panel herunter, wenn der
Bildschirmschoner startet, und zurück auf die Helligkeit des **Display**, wenn er
endet – durch ein Tippen oder aus Home Assistant. Bei 0, dem Standard, lässt der
Bildschirmschoner die Helligkeit, wie sie ist.

Die Helligkeit des Display bleibt der Wert, zu dem das Panel zurückkehrt: Verstellst
du sie, während der Bildschirmschoner läuft, änderst du diesen Wert, ohne dass der
Bildschirmschoner heller wird.

Für unterschiedliche Werte je nach Tageszeit stellst du beide aus einer Automation
ein. Diese hält den Bildschirmschoner bei 10 % und lässt das Panel tagsüber mit
100 % und nachts mit 50 % laufen:

```yaml
automation:
  - alias: "Kitchen panel: day and night brightness"
    triggers:
      - trigger: time
        at: "07:00:00"
        id: day
      - trigger: time
        at: "20:00:00"
        id: night
    actions:
      - action: number.set_value
        target:
          entity_id: number.kitchen_panel_screen_saver_brightness
        data:
          value: 10
      - action: light.turn_on
        target:
          entity_id: light.kitchen_panel_display
        data:
          brightness_pct: "{{ 100 if trigger.id == 'day' else 50 }}"
```

### Fotos aus Immich {#immich}

Mit einer Lizenz zeigt der Bildschirmschoner Fotos von deinem
[Immich](https://immich.app/)-Server: alle 30 Sekunden ein neues, aus einem
Album oder aus der ganzen Bibliothek. Wisch nach links oder rechts für das
nächste oder vorige Foto; tipp, oder wisch vom unteren Rand nach oben, um
zurück zum Dashboard zu kommen.

1. Öffne in Immich **Kontoeinstellungen → API-Schlüssel → Neuer
   API-Schlüssel**. Hak diese drei Berechtigungen an, alle nur zum Lesen, und
   sonst keine (nicht **Alles auswählen**):

   | Berechtigung | Wofür das Gerät sie braucht |
   |---|---|
   | `album.read` | die Liste der Alben zur Auswahl |
   | `asset.read` | das nächste Foto zufällig auswählen |
   | `asset.view` | dieses Foto laden |

   Der Schlüssel sieht, was sein Besitzer sieht: dessen Bibliothek, dessen
   Alben und die mit ihm geteilten Alben. Erstell ihn als der Nutzer, dessen
   Fotos erscheinen sollen.
2. Öffne in Home Assistant auf der Karte des Geräts **Konfigurieren** und wähle
   **Immich-Bildschirmschoner**. Gib die Adresse ein, unter der das Gerät Immich
   erreicht, zum Beispiel `http://192.168.1.20:2283`, und den Schlüssel.
3. Wähle ein Album oder **Alle Fotos**. Mit einem geteilten Album bestimmst du
   leicht, was an der Wand erscheint.
4. Stell **Bildschirmschoner-Stil** auf **Immich-Fotos**.

Das Gerät holt die Fotos selbst, in der Größe, die Immich für Bildschirme
erzeugt. Immich muss also vom Gerät aus erreichbar sein. Der Schlüssel bleibt auf
dem Gerät: Home Assistant zeigt ihn nie wieder an, und ein Werksreset entfernt ihn.

Für ein anderes Album öffne **Immich-Bildschirmschoner** erneut. Es öffnet sich
mit der Liste der Alben und fragt nicht nach dem Schlüssel. Um die Adresse oder
den Schlüssel zu ändern, hak dort **Immich-Adresse oder API-Schlüssel ändern**
an.

## Updates {#updates}

OS-Updates sind atomar und erscheinen in Home Assistant als `update`-Entität: Sie
vergleicht die installierte Version mit dem neuesten Release und bietet die
Installation per Fingertipp an. Jede Version bleibt als NixOS-Generation erhalten.
Macht ein Update Ärger, kannst du also zurückrollen (siehe [Wiederherstellung](#recovery)).

Das Gerät startet neu, um ein Update abzuschließen. **Beim Update von 1.3.0 oder
älter** tut es das noch nicht von selbst: Drück **Neu starten**, sobald das Update
installiert ist. Bis dahin schlägt der Schalter **Tastenleiste** mit einer Meldung
fehl, die dich bittet, das Gerät neu zu starten.

Das Gerät sucht stündlich nach neuen Releases. Um sofort nachzusehen, nutze in Home
Assistant **Einstellungen → Updates → ⋮ → Nach Updates suchen** (braucht die
Integration 1.2.1 oder neuer).

## Multiroom-Audio {#audio}

Das Dashboard ist auch ein Lautsprecher. Es bringt einen [Sendspin][sendspin]-Player
mit, sodass jedes Gerät mit Tonausgabe synchron in einer Multiroom-Gruppe mit deinen
anderen Lautsprechern spielen kann – dieselbe Musik, im Takt auf deutlich unter eine
Millisekunde genau.

[sendspin]: https://www.sendspin-audio.com/

### Was du brauchst {#what-you-need}

Sendspin besteht aus einem **Server**, der die Musik liefert, und **Playern**, die
sie empfangen. Das Dashboard ist nur ein Player. Der Server ist [Music
Assistant][ma] – installiere ihn in Home Assistant, falls du ihn noch nicht nutzt.
Auf der Seite des Dashboards gibt es sonst nichts zu konfigurieren: Der Player kündigt
sich über mDNS in deinem lokalen Netzwerk an, und Music Assistant findet ihn und
verbindet sich mit ihm.

[ma]: https://www.music-assistant.io/

Der Ton verlässt nie dein Netzwerk, und nirgends auf dem Weg gibt es ein
Cloud-Konto.

Die Verbindung ist verschlüsselt. Sendspin kann einen Server sich mit einem Player
**koppeln** lassen, bevor er spielt, mit einem Code, den der Player anzeigt. Das
Dashboard verlangt das noch nicht: Jedes Music Assistant in deinem Netzwerk kann
darauf spielen, ohne dass du etwas eintippen musst.

### Benutzung {#using-it}

Sobald das Gerät im Netzwerk ist, erscheint es in Music Assistant als Player, der
nach dem Gerät benannt ist – **Dashboard Assistant (ab12cd)**, passend zu dem Namen,
den die Home-Assistant-Integration verwendet. Schick Musik darauf wie auf jeden
anderen Lautsprecher, oder füge es einer Gruppe hinzu, dann bleibt es mit dem Rest
synchron.

Die Lautstärke regelst du in Music Assistant, nicht am Gerät.

### Musik vom Dashboard aus steuern {#controlling-music-from-the-dashboard}

Ist Music Assistant als Home-Assistant-**Add-on** installiert, fügt die Integration
dem Gerät automatisch eine Seite **Music Assistant** hinzu. Wähle sie über die
`Page`-Select-Entität aus oder wische am Gerät dorthin, und die vollständige
Oberfläche von Music Assistant erscheint auf dem Bildschirm – stöbere in der
Bibliothek und schick deine Auswahl an den eigenen Player des Geräts oder an jeden
anderen Lautsprecher im Haus.

Niemand muss sich anmelden. Seit Music Assistant 2.7 ist eine Anmeldung Pflicht, und
es führt eigene Konten, getrennt von denen in Home Assistant. Das Add-on wird aber
über Ingress von Home Assistant erreicht: Es erfährt, wer angemeldet ist, und legt
ein passendes Music-Assistant-Konto ohne Passwort an. Das Gerät ist bereits bei Home
Assistant angemeldet, also ist es auch schon bei Music Assistant angemeldet.

Zwei Dinge solltest du wissen:

- Dieses Konto ist ein normales Konto ohne Admin-Rechte. Zeigt das Dashboard keine
  Lautsprecher oder keine Musik, muss ihm ein Admin eventuell unter **Settings → User
  Management** in Music Assistant Zugriff geben.
- Wird der Browser einmal von Home Assistant abgemeldet, landet er wieder auf dem
  Home-Assistant-Dashboard und nicht auf dieser Seite – wie nach einem frischen Start.
  Wisch einfach zurück.

Ein **eigenständiger** Music-Assistant-Server – einer, der kein Home-Assistant-Add-on
ist – bekommt keine Seite, denn ohne Ingress gibt es nichts, womit sich das Gerät
anmelden ließe. Füge seine URL von Hand als Seite hinzu (unter **Konfigurieren**, siehe
[Seiten auswählen](../getting-started.md#pages))
und melde dich einmal am Gerät an.

### Ausschalten {#turning-it-off}

Die Integration stellt einen Schalter **Sendspin-Player** bereit. Ausschalten stoppt
den Player, und das Gerät verschwindet aus Music Assistant; Einschalten bringt es
sofort zurück. Die Einstellung übersteht einen Neustart.

Der Schalter trägt außerdem ein `status`-Attribut, das meldet, was der zugrunde
liegende Dienst tatsächlich tut (`active`, `inactive`, `failed`) – nützlich, wenn ein
Gerät eingeschaltet ist, aber keine funktionierende Tonausgabe hat.

### Eine andere Ausgabe wählen {#picking-a-different-output}

Geräte mit mehr als einer Ausgabe, etwa HDMI plus ein USB-DAC oder ein
Lautsprecher-HAT, spielen vielleicht auf der falschen. Wähle die richtige mit dem
Select **Audioausgabe** am Gerät in Home Assistant. Es listet jede Ausgabe des
Geräts auf, und ein USB-Lautsprecher erscheint dort, sobald er eingesteckt ist.

Die Wahl verlegt den gesamten Ton des Geräts: Musik über Sendspin und Ton vom
Dashboard selbst, etwa TTS oder eine Media-Karte. Sie übersteht einen Neustart.

### Ein Mikrofon wählen {#picking-a-microphone}

Das Select **Audioeingang** daneben wählt das Mikrofon, etwa ein USB-Mikrofon, eine
Freisprecheinrichtung oder den Eingang einer Soundkarte. Es bleibt nicht verfügbar,
bis das Gerät eines hat, und füllt sich, sobald eines eingesteckt ist. Noch nimmt
nichts auf dem Gerät davon auf; es ist für einen Sprachassistenten da. Wie bei der
Ausgabe übersteht die Wahl einen Neustart.

### Build-Optionen {#build-options}

`dashboardAssistant.sendspin.name` überschreibt den Namen des Players, `server` lässt
den Player sich mit einem bestimmten Server verbinden, statt darauf zu warten,
gefunden zu werden (nützlich, wo Multicast blockiert ist), `bufferMs` tauscht Latenz
gegen gleichmäßigere Wiedergabe, und `output` legt den Player auf ein Gerät fest,
statt das Select Audio output zu nutzen (`sendspin-cli -l` listet sie auf).
`dashboardAssistant.sendspin.enable = false` lässt den Audio-Stack ganz aus dem Image
heraus.

## Remotedesktop {#remote-access}

Manches ist an einem wandmontierten Touchscreen mühsam, etwa die Anmeldung bei Google
Kalender, damit eine Kalenderseite deine Termine zeigen kann. Dafür kann das
Dashboard seinen Bildschirm als Remotedesktop teilen, über VNC. Du siehst ihn auf
deinem Computer und benutzt deine eigene Tastatur und Maus, und alles, was du tust, passiert auf dem
Gerät.

Der Remotedesktop ist **aus**, bis du ihn in Home Assistant einschaltest. Nach einer Zeitspanne
schaltet er sich von selbst wieder aus, und nach einem Neustart des Geräts ist er
immer aus.

### Einschalten {#switching-it-on}

Das Gerät hat in Home Assistant zwei Entitäten:

- **Remotedesktop**: ein Schalter, der ihn startet und stoppt.
- **Remotedesktop-Zeitlimit**: wie viele Minuten er an bleibt, bevor er sich von
  selbst schließt, standardmäßig 15. Stell 0 ein, damit er an bleibt, bis du ihn ausschaltest.

Schalte den Schalter **Remotedesktop** ein und öffne seine Details. Die Attribute zeigen
alles, was du zum Verbinden brauchst:

| Attribut    | Was es ist                                              |
|-------------|---------------------------------------------------------|
| `address`   | Wohin du dich verbindest, z. B. `192.168.1.50:5900`     |
| `username`  | Immer `dashboard`                                       |
| `password`  | Ein neues Zufallspasswort, erzeugt für diese Sitzung    |
| `closes_at` | Wann der Remotedesktop sich selbst ausschaltet          |

Jedes Mal, wenn der Remotedesktop eingeschaltet wird, erzeugt das Gerät ein neues Passwort. Sobald
die Sitzung endet, funktioniert das alte Passwort nicht mehr. Home Assistant hält
das Passwort aus seinem Verlauf und aus Diagnose-Downloads heraus.

Solange der Remotedesktop an ist, zeigt das Gerät in seiner unteren Leiste eine rote Markierung
**● Fernzugriff**, damit jeder davor weiß, dass der Bildschirm gerade beobachtet
werden kann. Hast du die Leiste mit dem Schalter **Tastenleiste** ausgeblendet, ist
auch die Markierung ausgeblendet. Das Einschalten des Remotedesktops schaltet außerdem den Bildschirm ein und beendet
den Bildschirmschoner. Sonst würdest du auf ein dunkles Panel schauen.

### Welche VNC-App du nimmst {#which-vnc-app-to-use}

Die Verbindung ist immer verschlüsselt, und das Gerät lehnt VNC-Apps ab, die sie
nicht verschlüsseln können. Diese Apps funktionieren:

- [TigerVNC](https://tigervnc.org/) 1.13 oder neuer (Windows, macOS, Linux)
- [RealVNC Viewer](https://www.realvnc.com/en/connect/download/viewer/) (alle Plattformen, auch Smartphones)
- [Remmina](https://remmina.org/) (Linux)

Die in macOS eingebaute App **Bildschirmfreigabe** funktioniert nicht, weil sie die
Verbindung nicht so verschlüsseln kann, wie das Gerät es verlangt. Nimm auf einem
Mac TigerVNC oder RealVNC Viewer.

Beim ersten Verbinden bittet dich deine VNC-App vielleicht, den Schlüssel oder das
Zertifikat des Geräts zu bestätigen. Akzeptiere es. Der Schlüssel bleibt von Sitzung
zu Sitzung gleich, die App fragt also erst nach einem Werksreset wieder.

### Gut zu wissen {#good-to-know}

- Deine Maus und Tastatur funktionieren, aber das Gerät zählt sie nicht als
  Berührungen. Schaltet eine Home-Assistant-Automation den Bildschirm einige Zeit nach
  der letzten Berührung aus, kann das passieren, während du verbunden bist. Pausiere
  sie oder verlängere ihre Verzögerung, solange du arbeitest.
- Der Remotedesktop antwortet nur in deinem lokalen Netzwerk, wie der Rest des Geräts.
- Wenn du gar keinen Fernzugriff willst, lass den Schalter aus. Solange er aus ist,
  lauscht nichts auf VNC-Verbindungen.

## Türklingel ohne SIP {#doorbell}

Wenn Home Assistant das Klingeln erkennt und eine Kameraentität hat, kann es
den Besuch auf deinem Gerät anzeigen. Klingeltaster und Kamera können
getrennte Geräte sein.

1. Erstelle in Home Assistant eine Automation, die beim Klingeln auslöst.
2. Füge **Dashboard Assistant → Türkamera anzeigen** hinzu
   (`dashboard_assistant.show_doorbell`).
3. Wähle das Gerät und die Kameraentität aus. Speichere die Automation und
   führe die Aktionen zum Testen aus.

Das Gerät wacht auf und zeigt bis zu 30 Sekunden lang aktuelle Kamerabilder.
Tippe zum Schließen auf das Bild. Die Kamera muss JPEG-, PNG- oder WebP-Bilder
mit höchstens 2 MiB pro Bild liefern. Home Assistant fordert bis zu zwei Bilder
pro Sekunde an. Nach fünf Sekunden ohne neues Bild verschwindet das letzte.

Die Vorschau hat kein Mikrofon und keinen Türöffner. Für RTSP-Livevideo mit
Gegensprechen und Türöffner nutze die [Gegensprechanlage](#intercom). Ein
eingehender SIP-Anruf hat Vorrang vor der Vorschau.

## Gegensprechanlage {#intercom}

Mit einer Lizenz ist das Gerät die Innenstation deiner Türsprechanlage. Klingelt
jemand an der Tür, wacht der Bildschirm auf und zeigt, wer klingelt, mit großen
Tasten zum Annehmen, Sprechen, Tür öffnen und Auflegen. Alle Geräte, die du
einrichtest, klingeln zugleich, und das erste, das annimmt, bekommt den Anruf.

Sie funktioniert mit jeder Türstation, die SIP über eine Registrierungsstelle in
deinem Netz spricht. Eine Fritz!Box ist eine: die Telefonanlage, die die meisten
Haushalte in Deutschland schon haben. Das Gerät meldet sich dort an wie jedes
andere IP-Telefon. Sonst muss nichts laufen, nicht einmal Home Assistant.

### Was du brauchst {#intercom-what-you-need}

- Ein Gerät mit Lautsprecher und Mikrofon. Eingebauter Ton geht, aber mit einer
  USB-Freisprecheinrichtung, die ihre eigene Echounterdrückung mitbringt, hört
  sich dein Gegenüber weniger selbst.
- Eine SIP-Türstation, etwa eine 2N IP Verso, ein DoorBird oder eine Akuvox, und
  eine Registrierungsstelle, mit der beide sprechen, etwa eine Fritz!Box.
- Einen Lizenzschlüssel, der die Gegensprechanlage enthält.

### Einrichten {#intercom-setting-it-up}

1. Richte das Gerät in der Fritz!Box als IP-Telefon ein: **Telefonie →
   Telefoniegeräte → Neues Gerät einrichten → Telefon → LAN/WLAN (IP-Telefon)**.
   Wähl einen Benutzernamen und ein Kennwort dafür, zum Beispiel
   `dashboard-kitchen`. Das machst du einmal für jedes Gerät.
2. Richte auch die Türstation in der Fritz!Box ein, und lass ihre Klingeltaste
   die Geräte klingeln, die klingeln sollen. Merk dir ihre interne Nummer.
3. Öffne in Home Assistant auf der Karte des Geräts **Konfigurieren** und wähle
   **Gegensprechanlage**. Gib die Registrierungsstelle ein (`fritz.box` oder ihre
   Adresse), Benutzername und Kennwort aus Schritt 1, die Nummer der Türstation
   aus Schritt 2 und den Türcode.
4. Schalte **Gegensprechanlage** ein.

Der **Türcode** ist das, was das Gerät während des Gesprächs als Tastentöne an
die Türstation schickt, um die Tür zu öffnen. Du legst ihn in der Türstation
fest: bei einer 2N IP Verso zum Beispiel ist es der Code des Schalters, der den
Türöffner steuert.

Die **Nummer der Türstation** unterscheidet ihre Anrufe von allen anderen. Nur
ein Anruf von dieser Nummer klingelt als Tür, und nur er bekommt den Türcode.
Weißt du nicht, welche Nummer die Registrierungsstelle für sie zeigt, klingel an
der Tür und schau dir das Ereignis **Anruf** des Geräts in Home Assistant an: Es
zeigt die Nummer, von der der Anruf kam.

### Türkamera {#door-camera}

Trage unter **Konfigurieren → Gegensprechanlage** die RTSP-URL der **Türkamera**
ein, zum Beispiel `rtsp://kamera:8554/eingang`. Nutze einen lokalen Stream,
der RTSP über TCP unterstützt. Ein H.264-Stream mit 640 × 360 Pixeln eignet
sich für den Einstieg. Das Gerät dekodiert das Video in Software und zeigt
bis zu zehn Bilder pro Sekunde.

Das Kamerabild erscheint, wenn die eingerichtete Türstation anruft, und bleibt
während des Gesprächs sichtbar. Bei anderen Anrufen bleibt die Kamera aus.
Der Ton kommt über SIP. Du kannst auch bei einem Kameraausfall antworten und
die Tür öffnen. Das Gerät versucht während des Anrufs, die Kamera wieder zu
erreichen, und trennt die Verbindung beim Auflegen.

Lass das Feld leer, um die Adresse beizubehalten. Mit **Türkamera entfernen**
schaltest du auf reinen Ton zurück. Nutze ein vertrauenswürdiges lokales Netz,
denn `rtsp://` ist unverschlüsselt.

### Benutzung {#intercom-using-it}

Klingelt es, tipp auf **Annehmen**, um zu sprechen, oder auf **Ablehnen**.
Während des Gesprächs schickt **Tür öffnen** den Türcode, und **Auflegen**
beendet es. Home Assistant kann all das auch und löst bei jedem Klingeln ein
Türklingel-Ereignis aus, für Automationen wie eine Nachricht aufs Handy oder
Licht im Flur.

Auch andere können das Gerät über die Registrierungsstelle anrufen, etwa von
einem anderen Telefon an der Fritz!Box. Es klingelt genauso, aber der Bildschirm
zeigt **Eingehender Anruf**, und **Tür öffnen** gibt es nicht. In Home Assistant
löst so ein Anruf das Ereignis **Anruf** des Geräts aus statt des
Türklingel-Ereignisses.

### Anrufen {#intercom-calling-out}

Das Gerät kann auch selbst anrufen, die Türstation oder jede andere Nummer, die
die Registrierungsstelle kennt, etwa ein anderes Telefon an der Fritz!Box.
Solange die Gegensprechanlage ruht, zeigt die Leiste eine Taste **📞**. Tipp
darauf, und die Wähltastatur öffnet sich über dem ganzen Bildschirm: eine
Tastatur, **📞** zum Anrufen, **✕** zum Schließen und **⌫**, um die letzte Ziffer
zu löschen. Ein Anruf an eine getippte Nummer ist ein ausgehender Anruf.

Die Kurzwahl ist die Liste der Nummern, die du oft anrufst. Sie steht neben der
Tastatur, auf einem Bildschirm, der höher als breit ist, darunter. Ein Tipp auf
einen Eintrag ruft sofort an.

Die Wähltastatur schließt sich von selbst nach 60 Sekunden ohne Tipp und
sobald ein Anruf beginnt. Ein ausgehender Anruf erscheint dann auf dem
Klingelbildschirm als die gewählte Nummer, **Wird angerufen…** und **Auflegen**.
Sobald die Gegenseite annimmt, ist es ein Gespräch wie jedes andere. Ein
ausgehender Anruf endet von selbst nach 60 Minuten.

Die Kurzwahl richtest du unter **Konfigurieren → Gegensprechanlage** im Feld
**Kurzwahl** ein, einen Eintrag `Name = Nummer` pro Zeile, zum Beispiel
`Küche = 612`. Es sind bis zu 20 Einträge möglich. Ein Name hat bis zu 40
Zeichen. Eine Nummer besteht aus Ziffern, `*` und `#`, optional mit einem `+`
davor. Ist ein Eintrag falsch, lehnt Home Assistant die ganze Liste ab und sagt,
welcher. Lass das Feld leer, um die Liste zu löschen.

> [!NOTE] Gib die Registrierungsstelle als Adresse an, wenn dein Netz keinen DNS dafür hat
> Gibst du die Registrierungsstelle als Namen an, etwa `fritz.box`, muss das
> Gerät diesen Namen auflösen können. Kann es das nicht, wartet ein ausgehender
> Anruf mehrere Dutzend Sekunden, bevor er fehlschlägt. Trag stattdessen die
> IP-Adresse der Registrierungsstelle ein.

Während eines Gesprächs gibt es noch keine Tastatur, du kannst vom Gerät also
keine Tastentöne senden. Home Assistant sieht einen ausgehenden Anruf als **im
Gespräch**, ohne die Nummer. Es zählt ihn nicht, löst kein Ereignis dafür aus
und kann keinen auslösen.

### Gut zu wissen {#intercom-good-to-know}

- Das Mikrofon ist nur während eines Gesprächs an, nie während es klingelt oder
  ruht.
- Nur die Registrierungsstelle kann das Gerät anrufen. Ein Anruf von irgendwo
  sonst im Netz wird abgewiesen, und nichts außerhalb deines Netzes ist dafür
  erreichbar.
- Nur die Türstation bekommt den Türcode. Niemand sonst, der das Gerät anruft,
  kann darüber die Tür öffnen, auch nicht, wenn während seines Anrufs jemand in
  Home Assistant auf **Tür öffnen** tippt.
- Kennwort und Türcode bleiben auf dem Gerät. Home Assistant zeigt sie nie
  wieder an, und ein Werksreset entfernt sie.

## Bluetooth-Proxy {#bluetooth}

Ein Gerät läuft den ganzen Tag, in einem Raum für sich. Schalte seinen
**Bluetooth-Proxy** ein, und es wird ein weiterer Bluetooth-Adapter von Home
Assistant: Thermometer, Pflanzensensoren und Beacons in der Nähe des Geräts
erscheinen in Home Assistant, wie in der Nähe eines Bluetooth-Proxys von
ESPHome oder Shelly.

1. Schalte auf der Geräteseite in Home Assistant den **Bluetooth-Proxy** ein.
2. Das Gerät erscheint unter **Einstellungen → Geräte & Dienste → Bluetooth**.
   Sensoren, die es hört, finden ihre Integrationen wie gewohnt.

Er ist aus, bis du ihn einschaltest, und das Bluetooth-Funkmodul des Geräts
auch. Das Attribut `adapter` des Schalters zeigt, mit welchem Adapter er
lauscht; es ist leer, wenn das Gerät keinen hat.

### Was er kann

- Er gibt weiter, was Bluetooth-Geräte aussenden: genug für die meisten Sensoren.
- Verbinden kann er sich noch nicht. Schlösser, Lampen und Sensoren, die eine
  Verbindung brauchen, funktionieren über ihn nicht.

### Welcher Adapter

- **Raspberry Pi 4 und 5:** Das eingebaute Bluetooth funktioniert. Es teilt
  sich das Funkmodul mit dem WLAN, deshalb hört ein Pi im WLAN weniger, solange
  das Netz viel zu tun hat. Ein Netzwerkkabel oder ein USB-Adapter entlastet es.
- **Mini-PCs:** Das eingebaute Bluetooth der meisten Intel-Karten funktioniert.
  Für die beste Reichweite steck einen USB-Adapter von der Liste der
  [empfohlenen Adapter](https://www.home-assistant.io/integrations/bluetooth/#known-working-high-performance-adapters)
  von Home Assistant ein. Manche Adapter von Realtek und MediaTek melden jeden
  Sensor vorerst nur etwa alle zehn Sekunden.

## Wiederherstellung {#recovery}

Der Bildschirm des Geräts ist absichtlich langweilig. Er zeigt dein Dashboard, eine
Navigationsleiste und eine schreibgeschützte Info-Ansicht, und nichts darauf kann
ändern, wie das Gerät konfiguriert ist. Ein gemeinsam genutzter Bildschirm wird von
Gästen, Mitbewohnern und Kindern angefasst, und keiner von ihnen soll ihn
zurückrollen oder zurücksetzen können.

Deshalb läuft die Wiederherstellung über Home Assistant, auf der Seite des Geräts
unter **Einstellungen → Geräte & Dienste → Dashboard Assistant**. Jede Anfrage trägt
das Token, das das Gerät Home Assistant bei der Kopplung übergeben hat, und nichts
anderes in deinem Netzwerk kann das Gerät zurückrollen oder zurücksetzen.

[![Öffne deine Home-Assistant-Instanz und zeige die Dashboard-Assistant-Integration an.](https://my.home-assistant.io/badges/integration.svg)](https://my.home-assistant.io/redirect/integration/?domain=dashboard_assistant)

### Ein Update zurückrollen {#roll-back-an-update}

Jedes Update bleibt als NixOS-Generation erhalten, die vorherige Version liegt also
noch auf dem Gerät. Hat ein Update etwas kaputt gemacht, drück **Rollback**. Das
Gerät wechselt auf die Generation vor der aktuellen, startet neu und startet so
lange diese, bis es wieder ein Update einspielt.

Auf einem Gerät mit nur einer Generation, etwa einem frisch geflashten, wird der
Druck abgelehnt: Es gibt nichts, wohin es zurückgehen könnte.

> [!NOTE] Der automatische Rollback ist noch nicht eingeschaltet
> Ein Update, nach dem das Gerät das Netzwerk nicht mehr erreicht, lässt sich nicht
> aus Home Assistant zurückrollen, weil Home Assistant es dann auch nicht erreicht.
> Diesen Fall wird der automatische Start der vorherigen Generation nach einem
> fehlgeschlagenen Start abdecken; bis er eingeschaltet ist, flashe das Gerät neu
> oder schließ eine Tastatur an und wähle im Boot-Menü eine frühere Generation.

### Werksreset {#factory-reset}

**Werksreset** löscht die Kopplung des Geräts, seine Display-Einstellungen, seine
Seitenliste **und seine gespeicherten WLAN-Netzwerke** und startet dann neu. Home
Assistant entfernt gleichzeitig den Eintrag des Geräts, denn das Gerät kommt mit
einem neuen Token zurück, das der alte Eintrag nie verwenden könnte.

Mit einem Reset ziehst du ein Gerät zu einem anderen Home Assistant um oder in ein
anderes Haus:

- **Am Ethernet** kommt es von selbst zurück, und Home Assistant entdeckt es
  wieder.
- **Im WLAN** liest es die [Seed-Datei](../getting-started.md#seed-file) erneut, falls noch eine
  auf seinem Boot-Medium liegt, und verbindet sich mit diesem Netzwerk. Hast du sie
  gelöscht oder zieht das Gerät in ein anderes Netzwerk um, schreib zuerst eine neue.

Sobald es wieder im Netzwerk ist, füge es über die entdeckte Karte erneut hinzu, so
wie [Home-Assistant-Integration](../getting-started.md#integration) es beschreibt.

### Wenn der Eintrag schon weg ist {#if-the-entry-is-already-gone}

Ein Gerät koppelt sich einmal. Wurde sein Eintrag ohne vorherigen Werksreset
gelöscht oder das Home Assistant, zu dem es gehörte, ohne Backup neu installiert,
hält das Gerät noch seine alte Kopplung und weigert sich, sich erneut zu koppeln.
Nichts im Netzwerk kann das rückgängig machen, und das ist Absicht: Sonst könnte
jeder in deinem Netzwerk dein Gerät übernehmen. [Flashe es neu](../getting-started.md#flash)
und richte es wieder per Seed-Datei ein.

### Wenn das Netzwerk weg ist {#if-the-network-is-gone}

Home Assistant muss das Gerät erreichen können, es kann also keinem helfen, das sich
nicht mit dem Netzwerk verbindet.

- Leg eine [Seed-Datei](../getting-started.md#seed-file) auf einen USB-Stick und steck ihn ein. Das
  Gerät wendet sie an – das ist der Weg zurück ins WLAN.
- Schließ Ethernet an, das braucht überhaupt keine Konfiguration.
- Zieh die Karte oder die Disk heraus und lies das Journal direkt aus, oder flashe sie neu.
