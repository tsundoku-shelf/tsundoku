# E-Reader und Lese-Apps

Du musst nicht im Browser lesen. Tsundoku kann einen **Kobo**-E-Reader direkt versorgen und spricht **OPDS**, den Standard, mit dem viele Lese-Apps eine Bibliothek durchsuchen und Bücher laden.

Beide können sich nicht so anmelden wie ein Browser. Stattdessen bekommt jedes Gerät sein eigenes **App-Passwort**. Es funktioniert nur für den Katalog oder die Kobo-Synchronisierung, nie zur Anmeldung in der Web-App. Geht ein Gerät verloren, widerrufst du nur dieses Passwort.

## Ein App-Passwort anlegen

1. Öffne das Kontomenü, wähle **Mein Konto** und den Bereich **Geräte**.
2. Wähle unter **Lese-Apps und E-Reader** den Knopf **Gerät hinzufügen**.
3. Wähle die **Art des Geräts**: **Lese-App (OPDS)** oder **Kobo-E-Reader**.
4. Gib ihm einen **Namen**, an dem du es später erkennst, zum Beispiel „KOReader auf dem Pocketbook“.
5. Bei einem Kobo kannst du unter **Bibliotheken** einzelne auswählen, um die Synchronisierung einzuschränken. Ohne Auswahl werden alle deine Buch-Bibliotheken synchronisiert.
6. Wähle **Erstellen**.

Der nächste Bildschirm, **Gerät hinzugefügt**, zeigt, was du auf dem Gerät eintragen musst. **Kopiere das Passwort jetzt.** Es wird nur einmal angezeigt und kann danach nicht mehr abgerufen werden. Hast du es verloren, widerrufe das Gerät und lege ein neues an.

Jedes Gerät steht mit seiner Art, dem Erstellungsdatum und der letzten Nutzung samt Herkunft in der Liste. **Widerrufen** entfernt es (die App fragt „Wirklich widerrufen?“).

## Kobo

Tsundoku spielt den Store, mit dem sich dein Kobo synchronisiert. Es liefert deine EPUB-Bücher samt Covern, und der Lesefortschritt geht in beide Richtungen.

1. Lege wie oben ein Gerät der Art **Kobo-E-Reader** an.
2. Tsundoku zeigt eine Zeile, **Zeile für die Kobo-Konfiguration**, die so aussieht:

   ```
   api_endpoint=https://books.example.com/kobo/<token>
   ```

3. Verbinde den Kobo per USB-Kabel mit deinem Computer.
4. Öffne die Datei `.kobo/Kobo/Kobo eReader.conf` in einem Texteditor. Der Ordner `.kobo` ist versteckt.
5. Ersetze im Abschnitt `[OneStoreServices]` die Zeile `api_endpoint` durch die Zeile, die Tsundoku angezeigt hat.
6. Wirf den Kobo sicher aus und starte auf seinem Startbildschirm eine Synchronisierung.

Deine Bücher erscheinen nach einem Moment. Große Bibliotheken kommen in Paketen zu 100 pro Synchronisierung.

Gut zu wissen:

- Das Token in der Zeile ist das Passwort des Geräts. Wer es hat, kann lesen, was das Gerät lesen darf. Halte es also privat. Nutze nach Möglichkeit eine HTTPS-Adresse, denn das Token ist Teil der Adresse.
- Synchronisiert werden nur **EPUB**-Bücher. Comics, Manga, PDF, MOBI und AZW3 nicht.
- Ein Buch, das du in Tsundoku löschst oder das für dich nicht mehr sichtbar ist, verschwindet bei der nächsten Synchronisierung vom Kobo.
- Fortschritt, den du auf dem Kobo machst, erscheint im Web-Reader und umgekehrt. Eine Position aus dem Web-Reader erreicht den Kobo als Prozentwert, ein Buch kann sich also am Anfang öffnen und den Prozentwert zeigen.
- Um die Synchronisierung zu beenden, **widerrufe** das Gerät und stelle die ursprüngliche Zeile `api_endpoint=https://storeapi.kobo.com` in `Kobo eReader.conf` wieder her. Bücher, die schon auf dem Gerät sind, bleiben, bis du sie dort entfernst.

Weitere Einzelheiten, etwa zu HTTPS und zum Kobo-Store, stehen in der [Kobo-Referenz](../../kobo.md) (auf Englisch).

## OPDS-Apps

Viele Apps können einen OPDS-Katalog durchsuchen: zum Beispiel **KOReader** (E-Reader und Android), **Moon+ Reader** (Android), **Librera** (Android und iOS), **Panels** und **Chunky** (iPhone und iPad) sowie **Thorium Reader** (Windows, macOS, Linux). Nicht jede Kombination wurde getestet. Lege ein Gerät der Art **Lese-App (OPDS)** an. Der Ergebnisbildschirm zeigt die Katalog-Adressen und das Passwort.

Die Schritte unterscheiden sich von App zu App ein wenig, folgen aber immer demselben Prinzip:

1. Lege in der App einen neuen Katalog an (oft „OPDS-Katalog“, „Online-Katalog“ oder „Netzwerkbibliothek“ genannt).
2. Trage die **Katalog-Adresse** ein:

   | Standard | Adresse |
   | --- | --- |
   | OPDS 1.2, funktioniert mit fast jeder App | `https://books.example.com/opds/v1.2/catalog` |
   | OPDS 2.0 | `https://books.example.com/opds/v2/catalog` |

   Ersetze `books.example.com` durch die Adresse deines Servers. Fang mit OPDS 1.2 an; probiere 2.0, wenn die App es verlangt (Thorium tut das).
3. Gib deinen Tsundoku-**Benutzernamen** ein und als Passwort das **App-Passwort**, das du gerade angelegt hast. Dein normales Passwort funktioniert hier nicht.
4. Öffne den Katalog und stöbere.

Das findest du im Katalog (die Einträge sind englisch beschriftet, auch wenn die App auf Deutsch läuft):

- „Continue reading“: Bücher, die du angefangen und noch nicht beendet hast.
- „Recently added“: die neuesten Bücher.
- Deine **Bibliotheken**, darin ihre Serien, darin die Bände. Bücher ohne Serie stehen unter „Books without series“.
- **Suche** nach Serientitel, Buchtitel und Autor.

Du siehst nur, was du auch in der Web-App sehen darfst. Jedes Buch hat einen Download-Link in seinem Format (EPUB, PDF, CBZ und so weiter). Apps wie Panels und Chunky können Comics außerdem Seite für Seite lesen, ohne die ganze Datei zu laden. Das Lesen in einer OPDS-App ändert deinen Fortschritt in Tsundoku nicht.

Kann eine App den Katalog nicht öffnen, prüfe die Adresse, probiere den anderen OPDS-Standard, achte darauf, dass du das App-Passwort benutzt hast, und stelle sicher, dass dein Server vom Gerät aus per HTTPS erreichbar ist. Mehr steht in der [OPDS-Referenz](../../opds.md) (auf Englisch).

## Weiter

Zurück zur [Übersicht](index.md).
