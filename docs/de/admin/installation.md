# Installation

Diese Seite bringt Tsundoku mit Docker zum Laufen. Plane ein paar Minuten ein.

## Docker Compose

Lege eine `docker-compose.yml` an:

```yaml
services:
  tsundoku:
    image: ghcr.io/tsundoku-shelf/tsundoku:latest
    container_name: tsundoku
    ports:
      - "8080:8080"
    volumes:
      - ./data:/data                  # Datenbank, secret.key, Cover, Cache (zusammen sichern)
      - /pfad/zur/bibliothek:/library # deine Bücher, Manga und Comics
      - /pfad/zu/downloads:/downloads # hier legt dein Download-Client fertige Dateien ab
    security_opt:
      - no-new-privileges:true
    cap_drop:
      - ALL
    cap_add:           # nur was der Startschritt braucht, siehe "Als normaler Benutzer laufen"
      - CHOWN
      - DAC_OVERRIDE
      - FOWNER
      - SETUID
      - SETGID
    # environment:
    #   # Als Besitzer deiner Bibliotheksordner laufen (ermitteln mit: id -u && id -g).
    #   PUID: 1000
    #   PGID: 1000
    #   # Die Adresse, unter der du Tsundoku öffnest; Passkeys sind daran gebunden (braucht HTTPS).
    #   TSUNDOKU_PUBLIC_URL: https://books.example.com
    #   # Hinter einem Reverse-Proxy: dessen Adresse oder Netzwerk.
    #   TSUNDOKU_TRUSTED_PROXIES: 172.16.0.0/12
    restart: unless-stopped
```

Passe die beiden Pfade an und starte:

```sh
docker compose up -d
docker logs tsundoku        # zeigt das Einrichtungs-Token
```

## Als normaler Benutzer laufen

Der Container startet nur für einen Moment als root: Er setzt den Besitzer von `/data`, wechselt dann zu einem unprivilegierten Benutzer und startet Tsundoku mit diesem. Calibre, MuPDF und die Archiv-Werkzeuge, die nicht vertrauenswürdige Dateien lesen, laufen also nie als root. Sie bekommen außerdem eine minimale Umgebung (keine deiner `TSUNDOKU_*`-Einstellungen oder Geheimnisse) und Grenzen für Dateigröße, CPU-Zeit und, bei den leichten Werkzeugen, Speicher.

- `PUID` / `PGID` (Standard `1000` / `1000`) bestimmen Benutzer und Gruppe. Setze sie auf den Besitzer deiner Bibliotheksordner, denn Tsundoku schreibt in **verwaltete** Bibliotheken. Deine IDs findest du mit `id -u` und `id -g`.
- **Update:** Weicht der Besitzer von `/data` von `PUID:PGID` ab, wird er beim ersten Start einmalig (rekursiv) geändert. Bibliotheks- und Download-Ordner ändert Tsundoku nie; prüfe also, dass der Benutzer in verwalteten Bibliotheken schreiben darf. Dateien, die eine frühere Version (als root) dort angelegt hat, gehören root: Ändere ihren Besitzer einmal, siehe [Versionshinweise](release-notes.md#020-dezember-2026).
- Alternativ nimmst du Dockers `user: "1000:1000"`. Dann startet der Container nicht als root, `PUID`/`PGID` werden ignoriert und du musst `/data` selbst für diesen Benutzer beschreibbar machen; `cap_add` ist nicht nötig.
- `no-new-privileges` und `cap_drop: ALL` verhindern, dass der Prozess mehr Rechte bekommt. Die fünf Capabilities braucht nur der Startschritt: `CHOWN`, `DAC_OVERRIDE` und `FOWNER`, um `/data` zu übernehmen, `SETUID` und `SETGID`, um den Benutzer zu wechseln.

## Mit einfachem `docker run`

```sh
docker run -d --name tsundoku -p 8080:8080 \
  -v "$PWD/data":/data \
  -v /pfad/zur/bibliothek:/library \
  -v /pfad/zu/downloads:/downloads \
  --restart unless-stopped \
  ghcr.io/tsundoku-shelf/tsundoku:latest
```

## Volumes

| Mount | Nötig | Was es ist |
|---|---|---|
| `/data` | ja | Alles, was Tsundoku selbst besitzt, siehe unten. |
| `/library` | ja | Deine Bücher, Manga und Comics. Du kannst mehrere Ordner einhängen und sie beim Anlegen der Bibliotheken auswählen. Bibliotheken im Modus *Verwalten* werden umbenannt, konvertiert und beschrieben, der Mount muss dafür also schreibbar sein. Eine Bibliothek im Modus *Nur lesen* verändert nie eine Datei. |
| `/downloads` | nur für [Requests](requests.md) | Der Ordner, in den dein Download-Client fertige Downloads legt. |

Die Pfade im Container (`/library`, `/downloads`) sind nur Vorschläge aus dem Beispiel. In der Weboberfläche durchsuchst du das Dateisystem des Containers, wenn du einen Bibliotheksordner wählst, jeder eingehängte Pfad funktioniert also.

### Was in `/data` liegt

`TSUNDOKU_DATA_DIR` ist im Image `/data`.

| Pfad | Inhalt |
|---|---|
| `tsundoku.db` (und `tsundoku.db-wal`, `tsundoku.db-shm` im Betrieb) | Die SQLite-Datenbank: Bibliotheken, Benutzer, Lesefortschritt, Metadaten. |
| `secret.key` | 32-Byte-Schlüssel (Modus 0600), beim ersten Start erzeugt. Er verschlüsselt gespeicherte Geheimnisse: Zugangsdaten von Anbietern und Download-Clients, Passkey- und TOTP-Geheimnisse. |
| `covers/` | Cover-, Serien- und Autorenbilder, auch hochgeladene und Cover in Originalauflösung. |
| `avatars/` | Profilbilder. |
| `dictionaries/` | Offline-Wörterbücher für den Reader. |
| `originals/` | Originale konvertierter Dateien, so lange, wie die Bibliothek es vorgibt. |
| `trash/` | Aus *verwalteten* Bibliotheken gelöschte Dateien. |
| `cache/` | Wiederherstellbare Caches: `kepub/` (Kobo-Dateien), `pages/` (Comic-Seiten) und `speech/` ([Vorlesen](read-aloud.md)), je auf 2 GB begrenzt. |
| `narrations/` | Das Audio [vertonter Bücher](read-aloud.md#ganze-bücher-vertonen), eine MP3 je Buch, etwa 36 MB je Stunde. Ohne Grenze; gelöscht wird auf der Seite des Buchs. |

Halte `tsundoku.db` und `secret.key` zusammen, siehe [Backup und Updates](backup-and-updates.md).

## Image-Tags

| Tag | Inhalt |
|---|---|
| `latest` | das neueste Release |
| `x.y.z` (zum Beispiel `0.1.0`) | genau dieses Release, festgepinnt |
| `edge` | der aktuelle `main`-Branch, kann unfertige Arbeit enthalten |

Images gibt es für `linux/amd64` und `linux/arm64`; Docker wählt das passende. Pinne einen Versions-Tag, wenn du Updates lieber selbst bestimmst.

## Erster Start

1. Öffne das Log: `docker logs tsundoku`.
2. Solange es kein Konto gibt, gibt Tsundoku ein einmaliges **Einrichtungs-Token** als Warnung aus:

   ```
   level=WARN msg="no accounts yet: open Tsundoku in the browser and create the admin account with this setup token" token=C7QZM-KFR7H-4IFJZ-VTIYT
   ```

3. Öffne <http://localhost:8080> (oder die Adresse deines Servers) und mach mit den [Ersten Schritten](first-steps.md) weiter.

Bei jedem Start entsteht ein neues Token, bis der Admin existiert. Hast du es verloren, starte den Container neu und lies das Log noch einmal.

Als Nächstes setzt du Tsundoku hinter einen Reverse-Proxy, wenn es von außerhalb deines Heimnetzes erreichbar sein soll: [Reverse-Proxy und HTTPS](reverse-proxy.md).

## Aus dem Quellcode bauen

Du brauchst Go 1.26 oder neuer und Node.js 22 oder neuer.

```sh
make build        # baut die Web-App und die Go-Binärdatei nach bin/tsundoku
./bin/tsundoku    # startet auf http://localhost:8080
```

Ohne Docker ist der Datenordner standardmäßig `./data`. Die Binärdatei enthält weder Calibre noch MuPDF: Installiere sie selbst, wenn du Konvertierungen und PDF-Unterstützung willst (ohne sie scheitern die betroffenen Konvertierungen mit einer klaren Meldung).

Das Container-Image baust du mit `docker build -t tsundoku .` im Repository, oder du entfernst `image` aus der Compose-Datei und nimmst `build: .`.
