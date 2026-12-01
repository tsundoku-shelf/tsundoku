# NFO-Dateien

Metadaten zu **Serien** und **Autoren** liegen als NFO-Datei im jeweiligen Ordner. Das Format ist
XML im Stil von Kodi/Jellyfin, also mit jedem Texteditor lesbar und änderbar.

```
Bücher/
  Terry Pratchett/
    author.nfo
    Scheibenwelt/
      series.nfo
      01 - Die Farben der Magie.epub
Manga/
  Yotsuba&!/
    series.nfo
    Yotsuba&! v01.cbz
```

Metadaten einzelner Bände bleiben in der Datei selbst (OPF im EPUB, ComicInfo.xml im CBZ).

## series.nfo

```xml
<?xml version="1.0" encoding="UTF-8"?>
<series>
  <title>Yotsuba&amp;!</title>
  <sorttitle>Yotsuba</sorttitle>
  <originaltitle>よつばと!</originaltitle>
  <kind>manga</kind>                       <!-- book | manga | comic -->
  <status>ongoing</status>                 <!-- ongoing | ended | hiatus | cancelled -->
  <year>2003</year>
  <publisher>ASCII Media Works</publisher>
  <language>ja</language>
  <readingdirection>rtl</readingdirection> <!-- ltr | rtl | vertical -->
  <agerating>all</agerating>
  <summary>…</summary>
  <author>Kiyohiko Azuma</author>          <!-- mehrfach möglich -->
  <genre>Comedy</genre>                    <!-- mehrfach möglich -->
  <tag>Slice of Life</tag>                 <!-- mehrfach möglich -->
  <totalvolumes>15</totalvolumes>
  <uniqueid type="anilist">30104</uniqueid>
  <uniqueid type="mangadex">58be6aa6-…</uniqueid>
  <lockedfield>summary</lockedfield>       <!-- wird beim Metadaten-Abgleich nicht überschrieben -->
</series>
```

## author.nfo

```xml
<?xml version="1.0" encoding="UTF-8"?>
<author>
  <name>Terry Pratchett</name>
  <sortname>Pratchett, Terry</sortname>
  <born>1948-04-28</born>
  <died>2015-03-12</died>
  <biography>…</biography>
  <website>https://www.terrypratchettbooks.com</website>
  <uniqueid type="openlibrary">OL25712A</uniqueid>
  <lockedfield>biography</lockedfield>
</author>
```

## Regeln

- **Lesen:** Beim Scan liest Tsundoku vorhandene NFO-Dateien in jeder Bibliothek, auch im Modus *nur lesen*.
  Werte aus der NFO haben Vorrang vor Werten der Metadaten-Anbieter.
- **Schreiben:** Nur im Modus *verwalten* legt Tsundoku NFO-Dateien an und aktualisiert sie, wenn sich
  Metadaten ändern. Im Modus *nur lesen* bleiben sie unangetastet.
- **Gesperrte Felder:** Felder in `<lockedfield>` überschreibt der automatische Abgleich nie. Wer eine
  Zusammenfassung von Hand korrigiert, sperrt sie damit.
- **Anbieter-IDs:** `<uniqueid>` verknüpft die Serie fest mit einem Anbieter, sodass die Suche danach
  nicht mehr raten muss.
- Unbekannte Elemente werden beim Lesen ignoriert.
