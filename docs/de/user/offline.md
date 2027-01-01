# Offline lesen

Tsundoku lässt sich wie eine App auf Handy, Tablet oder Computer installieren. Bücher, die du auf dem Gerät speicherst, kannst du ohne Verbindung lesen, etwa im Zug oder im Flugzeug. Dein Fortschritt wird an den Server gesendet, sobald du wieder online bist.

## Die App installieren

Zum Installieren muss die Adresse des Servers mit `https://` beginnen. Frag deinen Admin, wenn die Knöpfe unten nicht erscheinen.

| Wo | Wie |
| --- | --- |
| Android (Chrome, Edge, Samsung Internet) | Die Seite bietet stattdessen die [Android-App](android-app.md) an: Wähle im Kontomenü **Android-App**. Die App braucht kein Chrome und behält die offline gespeicherten Bücher in der App selbst. Nach einem Update von App 1.x meldest du dich einmal neu an und speicherst sie erneut. |
| iPhone und iPad (Safari) | Safari hat keinen Installieren-Dialog. Wähle **App installieren** im Kontomenü oder **So geht’s** auf der Karte der Startseite und folge den Schritten: auf „Teilen“ tippen, dann „Zum Home-Bildschirm“, dann „Hinzufügen“. |
| Computer (Chrome, Edge) | Nutze das Installationssymbol in der Adressleiste oder **App installieren** im Kontomenü. |

Auf dem Handy zeigt die Startseite eine Karte, **Tsundoku installieren**, mit denselben Knöpfen. **Ausblenden** versteckt sie, und Tsundoku merkt sich das. Ist die App installiert, verschwinden der Menüeintrag und die Karte.

Installiert öffnet sich Tsundoku in einem eigenen Fenster ohne Browserleisten, und das App-Symbol hat eine Verknüpfung zu **Auf diesem Gerät**.

## Bücher offline speichern

- **Auf der Bandseite** wählst du **Offline speichern** neben **Lesen**. Während des Ladens siehst du den Fortschritt, und **Download abbrechen** stoppt ihn. Ist er fertig, heißt der Knopf **Auf dem Gerät**; damit kannst du das Buch wieder **Vom Gerät entfernen**. Hat sich die Datei auf dem Server inzwischen geändert, bietet der Knopf **Offline-Kopie aktualisieren** an.
- **Auf der Serienseite** lädt **Ungelesene Bände offline speichern** jeden Band, den du noch nicht fertig gelesen hast. Die Serie zeigt einen gemeinsamen Fortschritt und danach **Ungelesene Bände auf dem Gerät**. Damit ist auch das automatische Laden neuer Bände der Serie an, siehe unten.

Die Downloads laufen nacheinander. Ist das Gerät voll, stoppt der Download mit der Meldung „Nicht genug Speicherplatz auf diesem Gerät.“

Du kannst EPUB-, MOBI-, AZW3-, PDF-, CBZ-, CBR- und CB7-Dateien speichern. Comic-Bände können groß sein, prüfe also deinen Speicher.

### Neue Bände offline speichern

Im **⋯**-Menü einer Serie zeigt **Neue Bände offline speichern** einen Haken, wenn es für dieses Gerät an ist. **Ungelesene Bände offline speichern** schaltet es ebenfalls ein. Schaltest du es allein ein, zählen nur Bände, die danach dazukommen. Zum Ausschalten wählst du es noch einmal oder schaltest auf **Auf diesem Gerät** unter **Neue Bände laden** den Schalter der Serie aus. Gespeicherte Bücher bleiben. Brichst du einen laufenden Download der Serie ab, bleibt es an. Mit **Neue Bände automatisch laden** auf der Serienseite hat das nichts zu tun: Das holt neue Bände auf den Server.

Nie von selbst geladen werden: Bände, die du entfernt hast (von Hand oder durch **Gelesene Bücher automatisch entfernen**), abgebrochene Downloads und Bände, die schon gelesen sind, wenn Tsundoku sie zum ersten Mal sieht. Auch Vertonungen werden nicht mitgeladen.

- **Nur solange die App geöffnet** und online ist. Tsundoku schaut beim Start nach, wenn du zur App zurückkehrst und ab und zu, während sie sichtbar ist. Ist sie geschlossen, wird nichts geladen, denn iPhones, die Android-App und Firefox lassen Web-Apps das nicht.
- **WLAN**: Bei mobilen Daten oder Datensparen warten neue Bände. **Auch über mobile Daten** unter **Automatisch** auf **Auf diesem Gerät** ändert das. Wo der Browser die Art der Verbindung nicht verrät (iPhone, Firefox und die meisten Computer), wird über jede Verbindung geladen.
- **Voller Speicher**: Ein Band, der nicht passt, wird nicht begonnen und wartet, bis Platz ist. Ein fehlgeschlagener Download wird frühestens einen Tag später erneut versucht, höchstens dreimal.
- **Abmelden** schaltet es für alle Serien aus.

### Offline anhören

Ist ein Buch [vertont](reading.md#vertonte-bücher), fragt **Offline speichern**, ob du das Buch mit dem Vorlesen oder nur das Buch willst, jeweils mit der Größe. Eine Stunde Audio braucht etwa 36 MB, ein Roman oft 300 bis 400 MB. Bei einem Buch, das du schon gespeichert hast, wählst du **Vorlesen dazu speichern**.

Im Reader wählst du wie gewohnt **Vorlesen**. Um den Platz wieder freizugeben und das Buch zu behalten, wähle auf der Seite des Buchs **Vertont** und dann **Entfernen** neben der Größe auf diesem Gerät.

## Auf diesem Gerät

Öffne das Kontomenü und wähle **Auf diesem Gerät**.

Die gespeicherten Bücher sind nach Serien gruppiert, die Serien alphabetisch und die Bände nach Nummer; Bücher ohne Serie stehen unter **Einzelne Bücher**. Die Überschrift einer Serie führt zur Serie und zeigt, wie viele Bände auf dem Gerät sind und wie groß sie sind. Bei einer Serie, deren neue Bände geladen werden, steht dort auch **Lädt neue Bände** oder der Grund, warum etwas wartet. Wähle ein Buch aus, um es zu lesen; der Knopf daneben entfernt es vom Gerät. Laufende und fehlgeschlagene Downloads stehen darüber unter **Downloads**.

Die Einstellungen stehen in einer Spalte rechts. Auf schmaleren Bildschirmen und Handys öffnest du sie oben mit dem Knopf **Einstellungen**; der belegte und freie Speicher steht unter dem Titel.

- **Speicher**: wie viel Platz belegt und wie viel etwa noch frei ist, und **Alle entfernen**.
- **Synchronisierung**: wie viele Fortschritte noch auf das Senden warten, mit **Jetzt synchronisieren**, oder nur „Alles synchronisiert“.
- **Automatisch**: **Gelesene Bücher automatisch entfernen**, ein Schalter für dieses Gerät, anfangs aus, und **Auch über mobile Daten**, wenn du Serien hast, die neue Bände laden.
- **Neue Bände laden**: diese Serien mit der letzten Prüfung oder dem Grund, warum etwas wartet, jede mit einem Schalter. Eine ausgeschaltete Serie bleibt aufgeführt, bis du die Seite verlässt, sodass du sie wieder einschalten kannst, ohne etwas zu verlieren.

Ist der Schalter an, wird ein gespeichertes Buch vom Gerät entfernt, sobald du es fertig gelesen und geschlossen hast, auch wenn du es auf einem anderen Gerät beendet hast. Markierst du ein gespeichertes Buch auf diesem Gerät selbst als gelesen, fragt eine Meldung am unteren Rand, ob es auch hier entfernt werden soll; bis du antwortest, bleibt es. Ein gespeichertes Vorlesen wird mit entfernt. Auf dem Server wird nichts gelöscht. Entfernt wird, während das Gerät online ist. Neue Bände werden nur bei den Serien von selbst geladen, bei denen du das eingeschaltet hast. Sind beim Einschalten schon gespeicherte Bücher gelesen, fragt Tsundoku, ob es sie jetzt entfernen oder behalten soll. Ein Buch, das du behältst oder erst nach dem Lesen speicherst, bleibt, bis du es noch einmal fertig liest.

## Was offline funktioniert

| Funktioniert ohne Verbindung | Braucht eine Verbindung |
| --- | --- |
| Gespeicherte Bücher lesen, mit Inhalt, Suche im Buch und Seitenwechsel | In der Bibliothek stöbern, suchen und Requests |
| Vertonte Bücher anhören, die du mit dem Vorlesen gespeichert hast | Eine Vertonung starten und alle anderen Server-Stimmen |
| Dein Lesefortschritt, auf dem Gerät gehalten | Leser-Einstellungen ändern: Offline werden sie nicht gespeichert |
| **Auf diesem Gerät**, um gespeicherte Bücher zu öffnen und zu entfernen | Bücher öffnen, die du nicht gespeichert hast |

Startest du die App ohne Verbindung und hast gespeicherte Bücher, öffnet Tsundoku eine kleine Offline-Ansicht mit dem Hinweis „Du bist offline. Auf diesem Gerät gespeicherte Bücher kannst du weiterlesen.“, **Auf diesem Gerät** und dem Reader. Kommt die Verbindung zurück, lädt die App wieder normal.

Wörter nachschlagen braucht den Server und funktioniert offline nicht.

## Synchronisierung des Fortschritts

Solange du offline bist, hält der Reader deine letzte Position jedes Buchs auf dem Gerät. Sie wird an den Server gesendet, wenn die App startet, wenn das Gerät online geht und wenn du zur App zurückkehrst. Hast du dasselbe Buch inzwischen auf einem anderen Gerät gelesen, gewinnt das Lesen, das zuletzt stattfand, sodass eine alte Offline-Position nie neueren Fortschritt überschreibt. Das setzt voraus, dass die Uhr deines Geräts ungefähr richtig geht.

## Gut zu wissen

- **Abmelden entfernt alles.** Gespeicherte Bücher und noch nicht gesendete Positionen werden vom Gerät gelöscht, wenn du dich abmeldest oder sich ein anderer Benutzer auf ihm anmeldet. Denk daran, wenn du ein Gerät teilst.
- **Browser können Speicher freigeben.** Benutzt du die Seite lange nicht, kann dein Browser seinen Speicher leeren. Öffne die App auf dem iPhone deshalb ab und zu und prüfe vor einer Reise **Auf diesem Gerät**.
- Ein Buch wird so gespeichert, wie es in diesem Moment auf dem Server liegt. Nach einer späteren Änderung kannst du **Offline-Kopie aktualisieren** nutzen.

Die technischen Hintergründe stehen in der [Offline-Referenz](../../offline.md) (auf Englisch).
