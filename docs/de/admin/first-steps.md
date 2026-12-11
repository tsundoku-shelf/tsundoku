# Erste Schritte

Du hast Tsundoku installiert und das Einrichtungs-Token aus dem Log gelesen ([Installation](installation.md#erster-start)). Jetzt legst du das Admin-Konto und deine erste Bibliothek an.

## Das Admin-Konto anlegen

1. Öffne Tsundoku im Browser. Die Seite **Willkommen bei Tsundoku** fragt nach dem **Einrichtungs-Token** (Schritt 1 von 2).
2. Füge das Token aus `docker logs tsundoku` ein und wähle **Weiter**. Bindestriche, Leerzeichen und Groß- und Kleinschreibung spielen keine Rolle.
3. Wähle einen **Benutzernamen**, optional einen **Anzeigenamen** und ein Passwort (Schritt 2 von 2: **Dein Admin-Konto**).
4. Wähle **Admin-Konto anlegen**. Du bist sofort angemeldet.

Das Token belegt, dass du den Server betreibst. Sobald das Konto existiert, gilt es nicht mehr. Passwörter brauchen mindestens 12 Zeichen, dürfen nicht "tsundoku" enthalten oder dem Benutzernamen entsprechen und müssen etwas abwechslungsreich sein (mindestens vier verschiedene Zeichen). Eine Passphrase aus ein paar Wörtern ist völlig in Ordnung.

> **Hinweis:** Single Sign-on kann das erste Konto nicht anlegen. Den Admin richtest du immer mit dem Token ein.

## Eine Bibliothek anlegen

Eine Bibliothek besteht aus einem oder mehreren Ordnern mit einer Art von Inhalt. Öffne **Kontomenü › Verwaltung › Bibliotheken** und wähle **Erste Bibliothek anlegen** (später: **Bibliothek anlegen**).

| Einstellung | Was du wählst |
|---|---|
| **Name** | Beliebig, zum Beispiel "Manga". |
| **Inhalt** | **Bücher** (Romane und Sachbücher als EPUB, PDF, MOBI oder AZW3), **Manga** (japanische Comics in Bänden, als CBZ, CBR, CB7, PDF oder EPUB) oder **Comics** (westliche Comics und Hefte, als CBZ, CBR, CB7 oder PDF). Das bestimmt, wie Ordner gelesen werden, welche Anbieter Metadaten liefern und wie der Reader startet. Es lässt sich danach nicht mehr ändern. |
| **Ordner** | Ein oder mehrere Ordner aus dem Dateisystem des Servers, gewählt mit **Ordner wählen** (zum Beispiel `/library/books`). Mehrere Ordner erscheinen als eine Bibliothek. Die Ordner zweier Bibliotheken dürfen nicht ineinander liegen. |
| **Dateien** | Der Modus, siehe unten. |

### Modus: Nur lesen oder Verwalten

| Modus | Was Tsundoku tut |
|---|---|
| **Nur lesen** (*Read only*) | Verändert keine Dateien. Metadaten bleiben in der Datenbank. Das ist der Standard und der sichere Einstieg. |
| **Verwalten** (*Managed*) | Benennt um, sortiert ein, wandelt um und schreibt Metadaten in die Dateien (OPF in EPUBs, `ComicInfo.xml` in Comic-Archiven, dazu `series.nfo` und `author.nfo`). Importierte Downloads brauchen eine verwaltete Bibliothek. |

Für eine verwaltete Bibliothek wählst du außerdem das **Bibliotheksformat** (EPUB, KEPUB für Kobo, CBZ oder **Original behalten**), das Benennungsschema und ob Metadaten in die Dateien geschrieben werden. Von allein ändert sich nichts: Dateien werden nur umgewandelt und umbenannt, wenn sie neu sind oder wenn du **Ordnen** startest und die Vorschau bestätigst. Alles dazu steht in [Konvertierung und Benennung](conversion.md). Du kannst eine Bibliothek später von "Nur lesen" auf "Verwalten" umstellen.

Wähle **Anlegen und einlesen**. Änderungen, die du später an einer Bibliothek machst, gelten ab dem nächsten Scan.

### So werden Ordner zu Reihen

Die Ordnerstruktur bestimmt, zu welcher Reihe eine Datei gehört; die Metadaten der Datei liefern die Details. Diese Strukturen werden erkannt:

| Inhalt | Struktur |
|---|---|
| Bücher | `Autor/Serie/01 - Titel.epub` oder `Autor/Titel (Jahr).epub` (lose Dateien gehen auch) |
| Manga | `Serie/Serie v01.cbz`; die Nummer stammt aus `v01`, `Vol. 1`, `Band 1` oder einer Zahl am Ende |
| Comics | `Verlag/Serie (Jahr)/Serie #001 (Jahr).cbz` |

`ComicInfo.xml` hat Vorrang vor dem Dateinamen. Versteckte Ordner (mit Punkt am Anfang) sowie Ordner wie `@eaDir`, `#recycle` und `$RECYCLE.BIN` werden ignoriert. Details: [Scan-Referenz](../../scanning.md) (englisch).

## Was beim ersten Scan passiert

Tsundoku beginnt zu lesen, sobald du die Bibliothek anlegst. Die Bibliothekskarte zeigt den Fortschritt ("Dateien werden gesucht...", "N von M Dateien gelesen", "Metadaten werden gesucht...").

- Später werden nur neue und geänderte Dateien geöffnet, erneutes Einlesen ist also günstig.
- Verschobene oder umbenannte Dateien behalten ihren Lesefortschritt.
- Nicht lesbare Dateien (defekt oder mit DRM) werden trotzdem mit einem Fehler aufgeführt.
- **Sicherheitsnetz:** Fehlt ein Bibliotheksordner oder ist er leer, obwohl die Datenbank noch Bücher dafür kennt (ein nicht eingehängtes Laufwerk), bricht der Scan ab, ohne etwas zu ändern.
- Der erste Scan stellt keine Konvertierungen in die Warteschlange: Die vorhandene Sammlung gilt als bestehend. Konvertiert wird nur bei später hinzugekommenen Büchern oder wenn du **Ordnen** startest.
- Metadaten werden im Hintergrund gesucht, sobald du Anbieter eingeschaltet hast, siehe [Metadaten](metadata.md). Einige Anbieter ohne Schlüssel sind von Anfang an an (zum Beispiel Open Library und die Deutsche Nationalbibliothek).

## Später scannen

- Bibliotheken werden beim Start und danach jede Stunde neu eingelesen. Das änderst du mit `TSUNDOKU_SCAN_INTERVAL` ([Konfiguration](configuration.md)); es ist ein Intervall für alle Bibliotheken.
- **Scannen** auf der Bibliothekskarte scannt sofort. **Neu einlesen** (unter **Alles neu einlesen**) liest auch unveränderte Dateien erneut, etwa nach einem Update.
- Wenn du eine Bibliothek entfernst, verschwinden Lesefortschritt, Lesezeichen und bearbeitete Metadaten aus Tsundoku, die Dateien aber nie.

## Weiter

- [Leute hinzufügen](users.md) und festlegen, wer welche Bibliothek sieht.
- [Metadaten-Anbieter einschalten](metadata.md).
- [HTTPS davorsetzen](reverse-proxy.md), bevor du die Adresse weitergibst.
