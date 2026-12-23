# Metadaten

Tsundoku ergänzt im Hintergrund Zusammenfassungen, Autoren, Cover und Reihen-Infos aus Online-Anbietern und führt sie Feld für Feld zusammen. Du bestimmst, welche Anbieter gefragt werden, in welcher Reihenfolge und ob das Ergebnis in deine Dateien zurückgeschrieben wird. Werte aus deinen Dateien und deine eigenen Änderungen überschreibt ein Anbieter nie.

Die Admin-Seite ist **Kontomenü › Verwaltung › Metadaten** (Titel **Metadaten-Anbieter**). Die Anbieter sind nach Medientyp gruppiert (Bücher, Manga, Comics); wähle den Typ, um seine Liste zu sehen.

## Anbieter und Schlüssel

Die meisten Anbieter brauchen nichts. Diese brauchen ein Konto oder einen Schlüssel:

| Anbieter | Medien | Was du brauchst | Wo du es bekommst |
|---|---|---|---|
| Hardcover | Bücher | ein kostenloses API-Token | <https://hardcover.app/account/api> |
| Google Books | Bücher | optionaler, aber dringend empfohlener API-Schlüssel; ohne ihn ist das gemeinsame anonyme Tageskontingent meist aufgebraucht | <https://developers.google.com/books/docs/v1/using#APIKey> |
| ISBNdb | Bücher | ein **kostenpflichtiger** Schlüssel | <https://isbndb.com/isbn-database> |
| ComicVine | Comics, Manga in westlichen Ausgaben | ein kostenloser API-Schlüssel (nur nicht-kommerzielle Nutzung) | <https://comicvine.gamespot.com/api/> |
| Metron | Comics | ein kostenloses Konto: Benutzername und Passwort | <https://metron.cloud/accounts/signup/> |
| Thalia | Bücher, Manga, Comics | nichts; ein Webseiten-Anbieter, standardmäßig aus | <https://www.thalia.de> |

Die Seite zeigt je Anbieter, ob ein Schlüssel nötig ist (**Schlüssel nötig**, **Schlüssel gespeichert**, **Kein Schlüssel nötig**). Ein Anbieter, der Zugangsdaten braucht, lässt sich erst einschalten, wenn sie eingetragen sind.

Webseiten-Anbieter (Goodreads, Thalia, Bücherserien.de, Amazon, Kobo) lesen die Webseiten der Shops aus. Sie sind mit **Webseite** gekennzeichnet, standardmäßig aus, können kaputtgehen, wenn sich die Seite ändert, und verstoßen womöglich gegen die Bedingungen der Seite. Amazon zeigt Servern oft ein Captcha, dann pausiert der Anbieter für Stunden. Die `robots.txt` von Thalia untersagt automatisierten Clients die Suchseite (`/suche`), die die Thalia-Suche verwendet; entscheide selbst, ob du den Anbieter einschaltest.

Die übrigen Anbieter (Open Library, Apple Books, Deutsche Nationalbibliothek, Wikipedia, AniList, MangaDex, MangaUpdates, Kitsu) sind von Anfang an an. Bedingungen und Eigenheiten jedes Anbieters stehen in der [Metadaten-Referenz](../../metadata.md#providers) (englisch).

## Anbieter ein-, ausschalten und sortieren

1. Öffne die Zeile des Anbieters. Mit dem Schalter (**... verwenden**) schaltest du ihn ein oder aus.
2. Für einen Anbieter mit Schlüssel: wähle **Schlüssel eintragen** (**Schlüssel besorgen** öffnet die Anmeldeseite des Anbieters), füge ihn ein und wähle **Schlüssel speichern** oder **Speichern und einschalten**. Schlüssel werden verschlüsselt auf dem Server gespeichert (mit `secret.key`) und nie wieder angezeigt; **Schlüssel ersetzen** und **Schlüssel entfernen** gibt es bei Bedarf. Wenn du einen Schlüssel entfernst, wird der Anbieter ausgeschaltet.
3. Zieh den Griff (oder nimm die Pfeile), um die Reihenfolge festzulegen. Die Anbieter werden von oben nach unten gefragt, und **der erste mit einem Wert für ein Feld gewinnt**. Die Reihenfolge gilt für alle Bibliotheken dieses Medientyps.
4. Manche Anbieter haben **Einstellungen**, zum Beispiel die Sprache der Zusammenfassung bei MangaDex und Wikipedia oder den Shop bei Amazon und Kobo.

Einen Anbieter später einzuschalten, plant nichts von selbst ein: Nimm **Metadaten aktualisieren** für die Bibliothek (unten) oder warte auf die regelmäßige Aktualisierung.

## Abfragen und Aktualisieren

- **Neue Dateien** werden nach einem Scan automatisch abgefragt.
- **Metadaten aktualisieren** (unter **Bibliotheken neu abfragen**) fragt die Anbieter für jede Reihe und jedes Buch einer Bibliothek erneut ab. Werte aus deinen Dateien und deinen Änderungen bleiben.
- Die **regelmäßige Aktualisierung** wiederholt das für alte Einträge. Sie wird mit `TSUNDOKU_METADATA_REFRESH_INTERVAL` gesteuert (Standard `168h`, sieben Tage; `0` schaltet sie aus), siehe [Konfiguration](configuration.md).
- Der Kasten **Arbeit im Hintergrund** zeigt, was wartet, läuft, später erneut versucht wird oder fehlgeschlagen ist.

Ist ein Anbieter ausgelastet oder nicht erreichbar, wartet Tsundoku und versucht es später erneut; Zugangsdaten tauchen nie im Log auf.

## Prüfliste

Findet Tsundoku mehrere plausible Treffer für eine Reihe oder einen Band, rät es nicht. Diese Einträge warten in der **Prüfliste** (**Zur Prüfung**), erreichbar von der Bibliotheksseite und von der Admin-Seite Metadaten. Bibliothekare und Admins können je Eintrag den besten Treffer **Bestätigen**, einen anderen Kandidaten wählen (**Diesen nehmen**), **Von Hand suchen** oder sagen: **Nicht dieser**. Siehe [Matching in der Referenz](../../metadata.md#matching) (englisch).

## Felder einzeln übernehmen

Bibliothekare und Admins entscheiden feldweise. Nach **Zuordnen** und einem gewählten Treffer listet das Fenster **Vergleichen und übernehmen** für jedes Feld, das der Anbieter liefert, deinen aktuellen Wert neben dem des Anbieters, mit einem Kästchen je Feld. Übernommen werden nur die angehakten Felder. Die übrigen bleiben, wie sie sind, auch bei der nächsten Aktualisierung und auch, wenn sie leer sind. Die Lupe neben einem Feld im Bearbeiten-Fenster fragt alle Anbieter nur nach diesem Feld und listet die gefundenen Werte, mit den Anbietern, die sich einig sind; **Übernehmen** schreibt nur dieses Feld. Ein **Zurücksetzen** (Pfeil) gibt ein Feld wieder für die Anbieter frei. Einzelheiten: [Vergleichen und übernehmen](../../metadata.md#editing-by-hand) (englisch).

## Metadaten in Dateien schreiben

Nur Bibliotheken im Modus **Verwalten** werden beschrieben; Bibliotheken im Modus **Nur lesen** werden nie angefasst.

- Pro Bibliothek ist der Schalter **Metadaten in die Dateien schreiben** in den Einstellungen der Bibliothek (auch auf der Metadaten-Seite, dort als **Metadaten in Dateien schreiben**) standardmäßig an. Er hält die Metadaten in den Dateien kurz nach einer Änderung aktuell (etwa 30 Sekunden nach der letzten Änderung): die OPF in EPUBs, `ComicInfo.xml` in CBZ-Dateien sowie `series.nfo` und `author.nfo` in den Ordnern ([NFO-Dateien](../../nfo.md), englisch).
- **Jetzt in Dateien schreiben** schreibt alles der Bibliothek auf einmal. Dateien, die schon stimmen, werden nicht angefasst.
- Nicht geschrieben werden CBR, CB7, MOBI/AZW und PDF (ihre Metadaten bleiben in der Datenbank) sowie EPUBs mit DRM oder Signatur (übersprungen und im Log vermerkt).
- Das Schreiben ist ergänzend und sicher: Es entsteht eine temporäre Datei, die über das Original umbenannt wird, alles andere in der Datei wird byteweise kopiert, Rechte bleiben erhalten. Es gibt keine `.bak`-Kopie. Sichere deine Bibliothek also selbst ([Backup](backup-and-updates.md)), bevor du das Zurückschreiben für eine große Sammlung einschaltest.

Details: [Metadaten in Dateien schreiben](../../metadata.md#writing-metadata-to-files) (englisch).

## Referenz

- [Automatische Metadaten](../../metadata.md): Anbieter, Matching, Vorrang, Bearbeiten von Hand (englisch).
- [NFO-Dateien](../../nfo.md): das Format von `series.nfo` und `author.nfo` (englisch).
