# Tsundoku 📚

> *積ん読 (tsundoku)*: Bücher kaufen und ungelesen stapeln.

Tsundoku ist eine selbst gehostete Bibliothek und ein Reader für **Bücher, Manga und Comics**.
Es verwaltet deine Sammlung, lädt Metadaten automatisch aus mehreren Quellen, konvertiert Dateien
in dein gewähltes Bibliotheksformat, nimmt Requests über **Prowlarr** entgegen und bringt einen
anpassbaren Reader mit, der als **installierbare PWA** im Browser läuft.

> **Status:** frühes Grundgerüst, noch nicht nutzbar.

## Geplante Funktionen

- **Bibliotheken** für Bücher, Manga und Comics mit Serien, Bänden und Lesefortschritt
- **Reader** im Browser: EPUB, PDF, CBZ/CBR, anpassbar (Schrift, Ränder, Themes, Seitenmodus,
  Rechts-nach-links, Doppelseite, Webtoon-Scroll)
- **Konvertierung** in ein Zielformat pro Bibliothek (z. B. alles nach EPUB bzw. CBZ)
- **Metadaten** von mehreren Anbietern, zusammengeführt und als OPF / ComicInfo.xml gespeichert
- **Requests**: Suche über Prowlarr, Übergabe an qBittorrent / SABnzbd, automatischer Import
- **PWA**: installierbar, offline lesen
- **Mehrere Benutzer** mit eigenem Lesefortschritt und eigenen Reader-Einstellungen
- später: OPDS-Feed, Kobo-Sync

## Bibliotheksaufbau

Bibliothek → Serie → Band/Ausgabe → Datei, bei Büchern zusätzlich Autoren. Sammlungen fassen Serien
zusammen, ohne Dateien zu verschieben.

Jede Bibliothek hat einen Typ (Buch, Manga, Comic) und einen **Modus**:

- **verwalten**: Tsundoku benennt Dateien nach einem Schema um, sortiert sie ein und konvertiert sie ins Zielformat
- **nur lesen**: Ordner und Dateien bleiben unangetastet

Standard-Benennung im Modus *verwalten*:

| Typ | Schema |
|---|---|
| Bücher | `{Autor}/{Serie}/{Nr} - {Titel}.epub`, ohne Serie `{Autor}/{Titel} ({Jahr}).epub` |
| Manga | `{Serie}/{Serie} v01.cbz` |
| Comics | `{Verlag}/{Serie} ({Startjahr})/{Serie} #001 ({Jahr}).cbz` |

Metadaten liegen zusätzlich auf der Platte, damit die Bibliothek auch ohne Tsundoku vollständig bleibt:

- **Serien und Autoren:** `series.nfo` bzw. `author.nfo` im jeweiligen Ordner ([Format](docs/nfo.md))
- **Einzelne Bände:** in der Datei selbst (OPF im EPUB, ComicInfo.xml im CBZ)

## Benutzer und Rollen

| Rolle | Darf |
|---|---|
| Admin | alles, inkl. Benutzer, Einstellungen und Bibliotheken |
| Bibliothekar | Metadaten bearbeiten, Requests freigeben, Scans und Konvertierungen starten |
| Leser | lesen und Requests stellen (die freigegeben werden müssen) |

Pro Benutzer einstellbar: sichtbare Bibliotheken, Requests ohne Freigabe, Altersgrenze (z. B. für Kinderkonten).

## Tech-Stack

| Bereich | Wahl | Warum |
|---|---|---|
| Backend | Go (chi) | Ein schlankes Binary, schnell beim Scannen großer Bibliotheken und beim Streamen von Seiten aus Archiven |
| Datenbank | SQLite (WAL, FTS5), reiner Go-Treiber | Kein Zusatzdienst, Volltextsuche eingebaut |
| Frontend | React, Vite, TypeScript, TanStack Query, Motion | Großes Ökosystem, flüssige Animationen |
| PWA | vite-plugin-pwa (Workbox) | Installierbar, Offline-Cache |
| Reader | foliate-js (EPUB/MOBI/FB2), PDF.js, eigener Bild-Reader für Manga/Comics | |
| Konvertierung | Calibre `ebook-convert`, 7z / unar / MuPDF | Bewährte Werkzeuge, im Docker-Image enthalten |
| Metadaten | Open Library, Google Books, Hardcover, AniList, MangaDex, MangaUpdates, ComicVine, Metron | |
| Deployment | Docker (amd64/arm64) über GHCR | |

## Projektstruktur

```
cmd/tsundoku/      Einstiegspunkt des Servers
internal/config/   Konfiguration aus Umgebungsvariablen
internal/db/       SQLite und Migrationen
internal/server/   HTTP-API und Auslieferung der PWA
internal/library/  Scannen der Bibliotheksordner
internal/convert/  Formatkonvertierung
internal/metadata/ Metadaten-Anbieter
internal/nfo/      series.nfo und author.nfo lesen/schreiben
internal/requests/ Prowlarr und Download-Clients
web/               PWA (React + Vite), wird ins Binary eingebettet
```

## Entwicklung

Voraussetzungen: Go 1.26+, Node.js 22+.

```sh
make build        # baut die PWA und das Go-Binary nach bin/tsundoku
./bin/tsundoku    # startet auf http://localhost:8080

make dev-web      # Vite-Dev-Server mit Hot Reload (leitet /api an :8080 weiter)
make test         # go vet + go test
```

Konfiguration über Umgebungsvariablen:

| Variable | Standard | Bedeutung |
|---|---|---|
| `TSUNDOKU_ADDR` | `:8080` | Adresse des HTTP-Servers |
| `TSUNDOKU_DATA_DIR` | `./data` | Datenbank, Cover und Cache |

## Docker

```sh
docker compose up -d
```

Passe vorher in `docker-compose.yml` die Pfade zu Bibliothek und Downloads an.

## Lizenz

[AGPL-3.0](LICENSE)
