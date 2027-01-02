# Versionshinweise

Was sich in jeder Version für dich ändert und was beim Update zu tun ist. Die vollständige Liste der Änderungen steht im [Changelog](../../../CHANGELOG.md) (englisch). Wie du aktualisierst und zurückgehst, steht unter [Backup und Updates](backup-and-updates.md).

## 0.4.0 (Januar 2027)

Vorgelesene Bücher, eigene Bretter, mehr Automatik beim Offline-Lesen und ruhigere Regale.

### Vor dem Update

- **Mach ein Backup** des Datenordners. Das Update führt Datenbank-Migrationen aus, und eine ältere Version kann die migrierte Datenbank nicht lesen. Zurück auf 0.3.0 geht nur mit diesem Backup.
- Neue Pflichteinstellungen gibt es nicht. Kommst du von 0.2.0 oder älter, lies auch die Hinweise zu den Versionen dazwischen.

### Was sich anders verhalten kann

- **Angefangene Bücher:** Ein Buch gilt erst als angefangen, wenn es eine Minute lang offen war. Schaust du nur kurz hinein, bleibt es ungelesen oder, falls du es schon beendet hattest, gelesen.
- **Dateien aus Requests** werden in verwalteten Bibliotheken mit Benennungsschema von selbst umbenannt, meist wenige Minuten nach dem Import, sobald ihre Metadaten bekannt sind. Dateien, die schon in der Bibliothek sind, bleiben, wie sie sind; dafür ist weiter **Ordnen** da. Siehe [Konvertierung und Benennung](conversion.md).
- **Requests abbrechen:** Alle können ihre eigenen Requests jetzt auch abbrechen, während gesucht, heruntergeladen oder importiert wird. Der Download wird aus dem Client entfernt: Unfertige Daten werden gelöscht, fertige Dateien bleiben.
- **Lücken** zeigt auch Serien mit unbekannter Bandzahl, die Ansicht kann also länger sein als bisher.
- **Der Bildschirm bleibt an**, solange ein Buch im Reader offen ist. Nach 15 Minuten ohne Eingabe darf er wie gewohnt ausgehen.

### Neu

- **Vorlesen** für Bücher in EPUB, MOBI und AZW3, mit den Stimmen deines Geräts und ohne Einrichtung. In der Android-App braucht das Version 2.1.0. Siehe [Lesen](../user/reading.md#vorlesen).
- **Natürliche Stimmen vom eigenen Server**, mit einem optionalen zweiten Container, `tsundoku-voice`. Er läuft auf dem Prozessor oder einer NVIDIA-Grafikkarte und nutzt keinen Cloud-Dienst. Siehe [Vorlesen mit Server-Stimmen](read-aloud.md).
- **Vertonte Bücher:** Bibliothekare können ein ganzes Buch vorab vertonen lassen. Es läuft dann ohne Pausen zum Nachladen und lässt sich zum Offline-Hören speichern. Der Ton braucht etwa 36 MB pro Stunde im Datenordner und bleibt, bis ihn jemand löscht. Siehe [Lesen](../user/reading.md#vertonte-bücher).
- **Bretter**, eigene Regale für Serien, Bände und Bücher aus allen Bibliotheken. Siehe [Bibliothek](../user/library.md#bretter).
- **Neue Bände laden sich selbst herunter**, für Serien, die du offline speicherst und solange die App offen ist. In der Android-App braucht das Warten auf WLAN Version 2.2.0. Siehe [Offline lesen](../user/offline.md#neue-bände-offline-speichern).
- **Gelesene Bücher automatisch** vom Gerät **entfernen**, anfangs ausgeschaltet. Siehe [Offline lesen](../user/offline.md#auf-diesem-gerät).
- **Gelesene ausblenden** im Regal, mit dem Auge neben der Sortierung. Siehe [Bibliothek](../user/library.md#gelesene-ausblenden).
- **Zwei Farbvarianten für Tusche**, Farbtupfer und Holzschnitt. Schwarz-Weiß bleibt der Standard. Siehe [Erste Schritte](../user/getting-started.md#theme-und-farbmodus).
- **Gleich hohe Bücher** einer Reihe im Regal, anfangs ausgeschaltet. Siehe [Dein Konto](../user/account.md#regal).
- **Gelesen oder ungelesen mit einem Tipp** jetzt auch auf der Startseite.

### Verbessert und behoben

- Ein Bibliotheks-Scan entfernt ein Buch und seinen Lesefortschritt nicht mehr, wenn die Datei da ist, sich aber eine Zeit lang nicht öffnen lässt, wie es bei Docker Desktop vorkommen kann.
- **Auf diesem Gerät** ordnet gespeicherte Bücher nach Serien und nennt auch Bücher beim Namen, die noch laden.
- Der Kopf der Bibliotheksseiten bleibt auf breiteren Bildschirmen beim Scrollen sichtbar.
- Das Umblättern bei einer einzelnen Seite sieht aus wie eine echte Seite, und auf dem Handy springen die Seiten nicht mehr.
- Die Anzeige-Einstellungen des Buch-Readers schieben sich auf dem Handy über die Seite, statt den Text zusammenzudrücken.
- **Offline-Kopie aktualisieren** funktioniert wieder.
- Die vollständige Liste steht im [Changelog](../../../CHANGELOG.md).

## 0.3.0 (Dezember 2026)

Lesezeichen und Notizen, ganze Serien aus der Request-Suche, eine Ansicht aller fehlenden Bände, eine reichere Startseite und eine offizielle Android-App.

### Vor dem Update

- **Mach ein Backup** des Datenordners. Das Update führt Datenbank-Migrationen aus, und eine ältere Version kann die migrierte Datenbank nicht lesen. Zurück auf 0.2.0 geht nur mit diesem Backup.
- Doppelt geführte Autoren werden **beim ersten Start zusammengeführt**, wenn sich ihre Namen nur in Wortreihenfolge, Großschreibung oder Satzzeichen unterscheiden, etwa „King, Stephen“ und „Stephen King“. Deine Dateien ändern sich dadurch nicht, aber rückgängig machen lässt sich das Zusammenführen nicht.
- Neue Pflichteinstellungen gibt es nicht. Kommst du von 0.1.0, lies auch die Hinweise zu 0.2.0 weiter unten.

### Was sich anders verhalten kann

- **Wörterbücher**, die du installiert hast, werden für die besseren Worthinweise im Hintergrund neu geladen und gebaut, eines nach dem anderen. Das alte bleibt so lange benutzbar. Für spätere Updates schaltest du das unter Wörterbücher mit **Automatisch aktualisieren** ab.
- **Autorennamen:** Jede Bibliothek hat eine Einstellung, wie Namen angezeigt werden (*Vorname Nachname* oder *Nachname, Vorname*), jetzt auch für Manga und Comics. In verwalteten Bibliotheken bestimmt sie auch, wie Autorenordner und Dateinamen geschrieben werden.
- **Requests** sind vorsichtiger: Ein Release mit einer anderen oder ganz ohne Bandnummer wird nicht mehr automatisch geladen, und einzelne Bände gehen vor Paketen und Sammelausgaben. Passt noch nichts, sagt das die Release-Liste, und du kannst weiter von Hand wählen.
- **Seitenzahlen** kommen aus den Dateien und lassen sich nicht mehr bearbeiten. Bücher, die schon in der Bibliothek sind, bekommen ihre im Hintergrund.
- **Thalia** ist kein Metadaten-Anbieter mehr, weil der Shop Anfragen von Servern ablehnt. Schon übernommene Metadaten bleiben.
- **Reverse Proxy:** Beantwortet deiner `/.well-known/` selbst, leite `/.well-known/assetlinks.json` für die Android-App an Tsundoku weiter. Siehe [Android-App](android-app.md).

### Neu

- **Lesezeichen und Notizen** in Büchern, Comics und PDFs, für jeden Benutzer privat, zwischen Geräten abgeglichen und auch offline nutzbar. Siehe [Lesen](../user/reading.md#lesezeichen-und-notizen).
- **Ganze Serien anlegen** aus der Request-Suche und die gewünschten Bände auswählen. Siehe [Requests](../user/requests.md#eine-ganze-serie-anlegen).
- **Lücken**, eine Ansicht aller fehlenden Bände aller Serien, für Bibliothekare und Admins. Siehe [Requests](../user/requests.md#alle-fehlenden-bände-auf-einmal).
- **Startseite** mit sechs neuen Bereichen, darunter Als Nächstes, Erscheint bald und Dein Lesejahr. Unter **Anpassen** wählst du, welche du siehst.
- **Android-App**, mit einer eigenen für alte Geräte (Android 5 bis 7). Siehe [Android-App](../user/android-app.md). Schlägt ein Passkey in der App fehl, öffne einmal deinen Passwortmanager und prüfe, ob er entsperrt ist: Der Google Passwortmanager fragt manchmal erst nach seiner Passphrase. Oder melde dich mit deinem Passwort an.
- **Gelesen oder ungelesen mit einem Tipp** im Regal, für Bücher und ganze Serien, mit Rückgängig. Siehe [Bibliothek](../user/library.md#als-gelesen-markieren).
- **Vollbild** im Reader und eine Fortschrittsleiste unter scrollend gelesenen Büchern.
- **Bessere Worthinweise:** Jede Bedeutung eines Wortes hat ihre eigene Stufe und kurze Erklärung. Siehe [Wörterbuch](../user/dictionary.md).
- Bibliothekare können **eine einzelne Serie auf neue Bände prüfen** und **ein zweites Cover** direkt im Reader **löschen**.

### Verbessert und behoben

- Benutzer anlegen, Rollen ändern, Passwörter zurücksetzen und App-Passwörter anlegen geht wieder. In 0.2.0 fragte die Web-App nicht nach deinem aktuellen Passwort, deshalb schlug all das fehl.
- Der Reader bleibt nach einem Server-Update nicht mehr leer.
- Die Scroll-Ansicht von Büchern ist im Dunkelmodus dunkel und geht ins nächste Kapitel weiter.
- Worthinweise kommen wieder schnell.
- Angefragte Bände landen in der Serie, aus der sie angefragt wurden.
- Beim Identifizieren zählen Treffer mit falschem Autor viel weniger, und Tsundoku sagt, welcher Anbieter warum nicht geantwortet hat.
- Die vollständige Liste steht im [Changelog](../../../CHANGELOG.md).

## 0.2.0 (Dezember 2026)

Ein Sicherheits-Release mit neuen Werkzeugen, um Serien und Autoren in Ordnung zu halten.

### Vor dem Update

- **Mach ein Backup** des Datenordners. Das Update führt Datenbank-Migrationen aus, und eine ältere Version kann die migrierte Datenbank nicht lesen. Zurück auf 0.1.0 geht nur mit diesem Backup.
- **Der Container läuft nicht mehr als root.** Er setzt den Besitzer von `/data` und startet Tsundoku dann als `PUID`:`PGID` (Standard `1000`:`1000`). Beim ersten Start wird `/data` einmal an diesen Benutzer übergeben; bei einem großen Datenordner kann das einen Moment dauern. Bibliotheks- und Download-Ordner werden nicht verändert: Setze `PUID` und `PGID` auf den Besitzer deiner Bibliotheksordner (`id -u`, `id -g`), damit Tsundoku weiter in **verwaltete** Bibliotheken schreiben kann. Siehe [Als normaler Benutzer laufen](installation.md#als-normaler-benutzer-laufen).
- **Übergib deine verwalteten Bibliotheken an diesen Benutzer.** Version 0.1.0 lief als root, deshalb gehören die Ordner und Dateien, die sie in verwalteten Bibliotheken angelegt hat (Konvertierungen, Umbenennungen, `series.nfo`, `author.nfo`, Porträts), root, und manche kann nur root lesen. Ändere ihren Besitzer einmal, zum Beispiel auf dem Host:

  ```sh
  sudo chown -R 1000:1000 /pfad/zur/bibliothek
  ```

  oder, ohne Shell auf dem Host, mit einem Wegwerf-Container:

  ```sh
  docker run --rm -v /pfad/zur/bibliothek:/library alpine chown -R 1000:1000 /library
  ```

  Setz statt `1000:1000` deine Werte für `PUID`:`PGID` ein. Nur-Lesen-Bibliotheken, in die Tsundoku nie geschrieben hat, brauchen nichts.
- Wenn du die neue Härtung aus der Beispiel-Compose-Datei übernimmst (`no-new-privileges`, `cap_drop: ALL`), übernimm auch die fünf Einträge unter `cap_add`. Ohne sie kann der Startschritt `/data` nicht übernehmen.

### Was sich anders verhalten kann

- **Download-Clients:** Weiterleitungen auf eine andere Adresse werden nicht mehr befolgt. Leitet dein Client von `http://` auf `https://` um, trag die `https://`-Adresse ein. Wenn du einen gespeicherten Client auf einen anderen Server umstellst, gib sein Passwort oder seinen API-Schlüssel neu ein.
- **Importe:** Ohne Pfadzuordnung wird ein Download-Ordner abgelehnt, der der Datenordner oder ein Bibliotheksordner ist (oder einen davon enthält). `/data/downloads` ist in Ordnung. Scheitert ein Request mit einem Hinweis auf die Pfadzuordnung, richte eine unter [Requests und Downloads](requests.md) ein.
- **Single Sign-on:** Sitzungen, die über deinen Anbieter beginnen, enden nach 24 Stunden (`TSUNDOKU_OIDC_SESSION_HOURS`).
- **Dein Passwort als Bestätigung:** Benutzer anlegen, Rollen ändern, Passwort oder zweiten Faktor einer Person zurücksetzen und App-Passwörter anlegen fragen nach deinem aktuellen Passwort. Setzt ein Admin ein Passwort zurück, werden die App-Passwörter dieser Person widerrufen; änderst du dein eigenes Passwort, macht ein Häkchen (standardmäßig gesetzt) dasselbe. Kobo- und OPDS-Geräte brauchen dann ein neues App-Passwort.
- **Bibliothekare**, die nur einige Bibliotheken sehen, können keinen Autor mehr bearbeiten oder zusammenführen, der auch in anderen Bibliotheken vorkommt.
- **Sehr große Dateien** werden abgelehnt: Bilder über 100 Megapixel und PDFs über 10.000 Seiten. Comic-Archive, die mehr als 10.000 Seiten oder 8 GiB entpacken, werden nicht konvertiert.
- **Kobo:** Ältere Versionen haben das Kobo-Sync-Token ins Server-Log geschrieben. Wenn du alte Logs aufbewahrst oder weitergibst, widerrufe das Kobo-App-Passwort und leg ein neues an.

### Neu

- **Bände einer Serie von Hand pflegen:** Anzahl, Titel, Autoren und Erscheinungsdaten, Bände hinzufügen oder ausblenden. Deine Werte gehen den Anbietern vor und bleiben bei jeder Aktualisierung erhalten. Siehe [Bibliothek](../user/library.md#eine-serie).
- **Metadaten feldweise übernehmen:** aktuelle und neue Werte vergleichen und abhaken, was du willst, oder alle Anbieter nach einem einzelnen Feld durchsuchen.
- **Autoren bearbeiten und zusammenführen:** einen Namen korrigieren und verschiedene Schreibweisen derselben Person zusammenführen. Die Autorenansicht weist auf wahrscheinliche Doppelte hin.
- Die **Bibliotheksübersicht** hat jetzt auch den Schalter Regal / Autoren.
- Übersichtlichere **Release-Auswahl** mit klaren Download-Fehlern.

### Verbessert und behoben

- Die Prüfliste für Metadaten zeigt jede Serie und jedes Buch nur einmal.
- Weniger falsche Treffer aus anderen Serien; Bandlisten aus Wikipedia in der Sprache der Serie; Requests für einen fehlenden Band nehmen den Autor dieses Bandes.
- Bandtitel im Regal werden vollständig gezeigt, wenn nach dem Kürzen nur eine Klammer übrig bliebe.
- Das Nachschlagen im Wörterbuch hängt nicht mehr.
- Das Zurückschreiben von Metadaten in manche EPUB- und CBZ-Dateien schlug fehl; diese Aufträge laufen nach dem Update erneut.
- Das Cover eines gelöschten Buches taucht nicht mehr bei einem neuen Buch auf.
- Ein Request, der während des Imports abgebrochen wird, landet nicht mehr in der Bibliothek.
- Viele Sicherheitskorrekturen, aufgeführt im [Changelog](../../../CHANGELOG.md).

## 0.1.0 (Dezember 2026)

Das erste öffentliche Release. Was es alles enthält, steht im [Changelog](../../../CHANGELOG.md).
