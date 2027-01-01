# Konvertierung und Benennung

In einer Bibliothek im Modus **Verwalten** kann Tsundoku jede Datei in einem Format halten (zum Beispiel alles als EPUB oder CBZ) und Dateien und Ordner nach einem Schema benennen, das du wählst. Bibliotheken im Modus **Nur lesen** werden nie angefasst. Für Dateien, die schon da sind, ändert sich nichts von allein: Du prüfst zuerst eine Vorschau.

Alle Einstellungen findest du im Abschnitt **Dateien** der Bibliothek: **Kontomenü › Verwaltung › Bibliotheken**, **Bearbeiten**.

## Zielformat wählen

Das **Bibliotheksformat** bestimmt, in was Dateien umgewandelt werden:

| Bibliothek | Optionen | Was passiert |
|---|---|---|
| Bücher | **EPUB** | MOBI, AZW, AZW3 (und PDF, siehe unten) werden mit Calibre zu EPUB. EPUBs bleiben. |
| Bücher | **KEPUB (Kobo)** | Dasselbe, und EPUBs werden zu Kobo-EPUBs (`.kepub.epub`), die Kobo-E-Reader am liebsten mögen. |
| Manga, Comics | **CBZ** | CBR und CB7 werden als CBZ neu verpackt (ohne Neukomprimierung, `ComicInfo.xml` bleibt), PDFs werden in Seiten gerendert. |
| alle | **Original behalten** | Es wird nichts konvertiert. |

**PDF-Bücher auch konvertieren** / **PDFs auch in CBZ umwandeln** ist standardmäßig aus. PDF zu EPUB liefert oft schlechte Ergebnisse; PDF zu CBZ rendert die Seiten als Bilder, was zu gescannten Comics passt.

Zum Schutz des Servers werden PDFs mit mehr als 10000 Seiten nicht konvertiert, und eine Konvertierung wird abgebrochen, wenn die gerenderten Seiten mehr als 2 GiB Speicherplatz brauchen würden.

Für die Konvertierung brauchst du die Werkzeuge aus dem Docker-Image (Calibre, MuPDF); fehlt eines, scheitert der Auftrag mit einer klaren Meldung. Zwei Umgebungsvariablen steuern sie: `TSUNDOKU_CONVERT_WORKERS` (parallele Konvertierungen, Standard 1) und `TSUNDOKU_CONVERT_TIMEOUT` (Standard 10 Minuten pro Werkzeuglauf), siehe [Konfiguration](configuration.md#konvertierung).

Konvertiert wird, wenn:

- ein Scan **neue** Bücher in eine verwaltete Bibliothek mit Zielformat aufnimmt (der allererste Scan nicht: Vorhandenes gilt als bestehend),
- ein importierter Download vom [Request-Import](requests.md) abgelegt wird,
- du ein einzelnes Buch von Hand konvertierst (Abschnitt **Datei** in seinem Bearbeiten-Dialog) oder **Ordnen** startest.

## Benennungsschema

Unter **Benennungsschema** wählst du **Standard** oder **Eigenes**. Standard ist so, wie Tsundoku neue Dateien schon immer einsortiert:

| Inhalt | Mit Serie | Ohne Serie |
|---|---|---|
| Bücher | `Autor/Serie/01 - Titel` | `Autor/Titel (Jahr)` |
| Manga | `Serie/Serie v01` | `Titel/Titel` |
| Comics | `Serie (Jahr)/Serie #001 (Jahr)` | `Titel (Jahr)/Titel (Jahr)` |

Ein eigenes Schema ist ein Pfad relativ zum Bibliotheksordner, mit `/` zwischen den Ordnern; die Dateiendung kommt automatisch dazu. Mit **Platzhalter einfügen** fügst du Werte ein (die Oberfläche zeigt sie in deiner Sprache, also `{Autor}`, `{Autor sortiert}`, `{Serie}`, `{Serienjahr}`, `{Nummer}`, `{Titel}`, `{Jahr}`, `{Verlag}`, `{Sprache}`, `{ISBN}`; die englischen Namen `{author}`, `{author_sort}`, `{series}`, `{series_year}`, `{number}`, `{title}`, `{year}`, `{publisher}`, `{language}`, `{isbn}` werden ebenfalls akzeptiert). `{number:00}` und `{number:000}` füllen die Nummer mit Nullen auf.

Leere Werte verschwinden samt dem Text davor, aus `{number:00} - {title}` ohne Nummer wird also nur der Titel, und `{title} ({year})` ohne Jahr verliert die Klammern. Bücher ohne Serie haben keine Nummer, ihr Schema darf deshalb weder `{number}` noch `{series_year}` enthalten. Zeichen, die in Dateinamen nicht erlaubt sind, werden durch ähnlich aussehende ersetzt. Bei Buchbibliotheken wählst du unter **Autor im Namen** zwischen **Vorname Nachname** und **Nachname, Vorname**.

Die **Vorschau** zeigt beim Tippen echte Beispiele aus deiner Bibliothek und Fehler wie einen unbekannten Platzhalter. Ein Schema zu speichern ändert keine vorhandene Datei. Dateien aus Anfragen bekommen ihren endgültigen Namen, sobald ihre Metadaten gefunden sind, meist wenige Minuten nach dem Import. Halte die Reihe als Ordner in deinem Schema, damit ein späterer Scan sie wiederfindet. Alle Regeln: [Namensschemata in der Referenz](../../conversion.md#naming-templates) (englisch).

## Eine vorhandene Sammlung ordnen

**Ordnen** (*Organise*) auf der Bibliothekskarte bringt die schon vorhandenen Dateien mit dem Schema und dem Zielformat in Einklang. Es läuft nie von selbst: Dateien, die schon vorher da waren, werden nur durch **Ordnen** umbenannt.

1. Öffne **Ordnen**. Du bekommst nur eine Vorschau: **Das ist nur eine Vorschau. Noch wurde nichts verändert.** Sie zählt, was umbenannt und konvertiert würde, was unverändert bleibt und was ein **Konflikt** ist (zwei Dateien wollen denselben Namen, das Ziel existiert schon und so weiter). Konflikte werden übersprungen.
2. Filtere die Liste (**Umbenennen**, **Konvertieren**, **Konflikte**) und prüfe ein paar Einträge.
3. Wähle **N Änderungen anwenden**. Es läuft im Hintergrund, du kannst die Seite verlassen. **Abbrechen** hält nach der aktuellen Datei an; bereits verschobene Dateien bleiben.
4. Konvertierungen laufen nacheinander. Jedes Ergebnis wird geprüft, bevor das Original ersetzt wird.

Bücher behalten bei Umbenennung und Konvertierung ihre Identität, Lesefortschritt, Metadaten und Request-Verknüpfungen bleiben also erhalten.

## Originale behalten

**Originale nach Konvertierung** legt fest, wie lange das Original einer konvertierten Datei aufbewahrt wird: **Sofort löschen**, **7 Tage behalten**, **30 Tage behalten** (Standard), eine Anzahl Tage oder **Dauerhaft behalten**. Originale liegen unter `originals/` im Datenordner. Dieselbe Frist gilt für Dateien, die du aus einer verwalteten Bibliothek löschst: Sie landen in `trash/` im Datenordner, statt sofort zu verschwinden (bei "Sofort löschen" werden sie endgültig entfernt).

> **Hinweis:** Originale und Papierkorb belegen Platz im Datenordner und gehören zu dem, was du vielleicht sichern willst. Abgelaufene werden stündlich aufgeräumt.

## Sicherheit und Wiederherstellung

- Eine Konvertierung läuft in einem versteckten Ordner `.tsundoku-tmp` innerhalb der Bibliothek, wird geprüft (lässt sich öffnen, hat Inhalt, bei Neuverpackung dieselbe Seitenzahl) und erst dann eingetauscht. Eine fehlgeschlagene Konvertierung lässt das Original unberührt und hält den Fehler fest.
- **Kontomenü › Konvertierungen** (für Bibliothekare und Admins) listet jeden Auftrag mit seinem Status. Bei einem fehlgeschlagenen siehst du die **Details**, dann **Erneut versuchen** oder **Alle erneut versuchen**.
- **Original wiederherstellen** legt das Original zurück, solange es noch aufbewahrt wird; das Buch bleibt dasselbe. Danach wird die Datei nicht von selbst wieder konvertiert.
- Umbenennungen laufen Datei für Datei; nach einem Absturz erkennt der nächste Scan die verschobenen Dateien und behält ihre Identität.
- Mach vor dem ersten **Ordnen** einer großen Sammlung ein [Backup](backup-and-updates.md) der Bibliotheksordner. Tsundoku sichert deine Bibliothek nicht für dich.

Mehr Tiefe: [Konvertierungs-Referenz](../../conversion.md) (englisch).
