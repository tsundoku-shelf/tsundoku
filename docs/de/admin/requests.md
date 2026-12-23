# Requests und Downloads

Mit Requests bitten Leute um einen Titel, der ihnen fehlt. Tsundoku durchsucht deine Indexer über **Prowlarr**, übergibt das beste Release an einen **Download-Client** und importiert den fertigen Download in die passende Bibliothek. Das ist optional; ohne Einrichtung lässt sich die Seite **Requests** zwar öffnen, aber nichts suchen.

Du brauchst:

1. ein laufendes **Prowlarr** mit deinen Indexern,
2. mindestens einen **Download-Client** (qBittorrent, Transmission, Deluge, SABnzbd oder NZBGet),
3. eine **verwaltete** Bibliothek für jede Art, in die importiert werden soll,
4. einen Ordner, den Download-Client und Tsundoku erreichen (das Volume `/downloads`).

Alle Einstellungen findest du unter **Kontomenü › Verwaltung › Downloads**.

## 1. Prowlarr verbinden

1. Kopiere in Prowlarr den API-Schlüssel unter **Settings, General, API Key**.
2. Trage in Tsundoku in der Prowlarr-Karte die **Adresse** (zum Beispiel `http://prowlarr:9696`, wenn beide im selben Docker-Netzwerk laufen) und den **API-Schlüssel** ein.
3. Wähle **Verbindung testen**. Du solltest "Verbunden, Version ..." sehen.
4. Wähle unter **Suchkategorien** die Indexer-Kategorien, in denen für jeden Typ gesucht wird (Bücher standardmäßig `7020`, Manga und Comics `7030`). **Von Prowlarr neu laden** holt die Kategorienliste deines Prowlarr. Leer heißt alle Kategorien.
5. Schalte **Prowlarr verwenden** ein und speichere.

Schlüssel und Passwörter werden verschlüsselt gespeichert und nie wieder angezeigt; lass ein Geheimnisfeld leer, um den gespeicherten Wert zu behalten.

## 2. Einen Download-Client hinzufügen

Wähle **Client hinzufügen** und fülle aus:

| Typ | Protokoll | Adresse und Anmeldung |
|---|---|---|
| qBittorrent | Torrent | Adresse der Weboberfläche, Benutzername und Passwort (ab qBittorrent 4.1) |
| Transmission | Torrent | Webadresse (`/transmission/rpc` wird ergänzt), optional Anmeldung |
| Deluge | Torrent | Adresse der Weboberfläche und ihr Passwort; Labels brauchen das Label-Plugin von Deluge |
| SABnzbd | Usenet | Adresse und API-Schlüssel (SABnzbd: **Config, General, API Key**) |
| NZBGet | Usenet | Adresse, Benutzername und Passwort der Weboberfläche |

Weitere Felder:

- **Kategorie** (bei Deluge und Transmission **Label**): Unter diesem Namen legt Tsundoku seine Downloads an und sieht auch nur diese.
- **Priorität**: Sind für ein Protokoll mehrere Clients aktiv, kommt die kleinste Zahl zuerst dran; lehnt einer ab, wird der nächste versucht.
- **Diesen Client verwenden**: der Ein/Aus-Schalter.
- **Nach dem Import entfernen**: bei Usenet standardmäßig an (die Dateien werden in die Bibliothek verschoben), bei Torrents aus (der Torrent wird weiter geseedet, die Bibliothek bekommt einen Hardlink oder eine Kopie).

Nutze **Verbindung testen**, bevor du speicherst. Unter **Bevorzugtes Protokoll** (**Usenet**, **Torrent** oder **Egal**) legst du fest, was gewinnt, wenn zwei Releases sonst gleich gut sind; ein besseres Format oder die richtige Sprache zählt weiterhin mehr.

## 3. Pfadzuordnung: das Volume `/downloads`

Tsundoku findet einen fertigen Download über den Pfad, den der Client meldet. Läuft der Client in einem anderen Container oder auf einem anderen Rechner, meldet er seine eigenen Ordnernamen, die Tsundoku vielleicht nicht kennt.

Am einfachsten hängst du **denselben Host-Ordner unter demselben Pfad** in beide Container ein (zum Beispiel `/downloads`); dann ist keine Zuordnung nötig. Sonst öffnest du beim Client **Erweitert** und trägst die Zuordnung ein:

| Feld | Beispiel | Bedeutung |
|---|---|---|
| **Pfad im Client** | `/data/torrents` | so sieht der Client den Ordner |
| **Derselbe Ordner in Tsundoku** | `/downloads` | derselbe Ordner, wie Tsundoku ihn sieht |

Der vom Client gemeldete Anfang wird durch den lokalen ersetzt. Beide Felder müssen gesetzt sein (oder beide leer), und der lokale Pfad muss absolut sein. Windows-Pfade wie `C:\Downloads` funktionieren auf der Client-Seite.

```yaml
services:
  tsundoku:
    volumes:
      - /srv/downloads:/downloads        # Tsundoku sieht /downloads
  qbittorrent:
    volumes:
      - /srv/downloads:/data/torrents    # der Client sieht /data/torrents
# Zuordnung: /data/torrents -> /downloads
```

Meldet der Client einen Pfad, den Tsundoku nicht lesen kann, scheitert der Request mit "Die heruntergeladenen Dateien liegen nicht unter ... Prüfe die Pfadzuordnung des Download-Clients."

> **Hinweis:** Prowlarr gibt dem Client eine Download-Adresse, die auf Prowlarr selbst zeigt. Der Client muss Prowlarr unter der Adresse erreichen können, die du in Tsundoku eingetragen hast.

## 4. Das Importziel wählen

Wähle in der Karte **Importieren in** für jede Art (Bücher, Manga, Comics) eine Bibliothek. **Automatisch** funktioniert, wenn es genau eine verwaltete Bibliothek dieser Art gibt. Bibliotheken im Modus **Nur lesen** sind nie Ziele: Ohne verwaltete Bibliothek schlagen Importe fehl.

Ein Request von einer Reihenseite wird in die Bibliothek dieser Reihe importiert und der Reihe hinzugefügt, auch wenn hier eine andere Bibliothek gewählt ist. Das gilt nur für verwaltete Bibliotheken; bei einer Reihe in einer Bibliothek im Modus **Nur lesen** wird die gewählte Bibliothek verwendet.

Der Import wählt die beste Datei (Bücher: EPUB, AZW3, MOBI, PDF; Comics: CBZ, CBR, CB7, PDF, EPUB), benennt sie nach dem [Benennungsschema](conversion.md#benennungsschema) der Bibliothek, legt sie ab, scannt die Bibliothek, plant die Metadatensuche ein und markiert den Request als verfügbar. Torrents werden per Hardlink verknüpft (oder kopiert, wenn die Ordner auf verschiedenen Dateisystemen liegen), Usenet-Downloads werden verschoben. Eine Datei ersetzt nie eine vorhandene; ist der Band schon in der Bibliothek, endet der Request mit "already in library".

## Wer anfragen darf, wer freigibt

- Jede angemeldete Person kann suchen und Requests stellen (Leser, Bibliothekare und Admins).
- Ein Request von einem Leser startet mit **Freigabe nötig**, außer für diesen Benutzer ist **Requests ohne Freigabe** in den [Benutzern](users.md) gesetzt. Requests von Bibliothekaren und Admins sind sofort freigegeben.
- Bibliothekare und Admins sehen alle Requests auf der Seite **Requests** (Reiter **Freigabe**) und können freigeben, ablehnen, ein Release von Hand wählen, pausieren, wiederholen oder abbrechen. Leser sehen nur ihre eigenen und keine Serverpfade.
- Die Suche nutzt die Metadaten-Anbieter, die du eingeschaltet hast; schalte also mindestens einen ein ([Metadaten](metadata.md)).

## Wenn etwas schiefgeht

Der Request zeigt einen kurzen Grund. Die häufigsten:

| Meldung | Was du prüfst |
|---|---|
| Prowlarr ist noch nicht eingerichtet / Prowlarr antwortet nicht | Schritt 1 und ob Prowlarr vom Container aus erreichbar ist |
| Für diese Art von Release ist kein Download-Client eingerichtet | ein Client mit passendem Protokoll (Torrent oder Usenet) ist eingeschaltet |
| Die heruntergeladenen Dateien liegen nicht unter ... | Pfadzuordnung, siehe oben |
| Keine Berechtigung zum Lesen von ... | Rechte des Download-Ordners für Tsundoku |
| Keine verwaltete Bibliothek für den Import | Schritt 4 und ob eine **verwaltete** Bibliothek dieser Art existiert |

Bibliothekare können einen Import am Request wiederholen, sobald die Ursache behoben ist. Details zum ganzen Ablauf, zur Bewertung und zu beobachteten Reihen: [Requests-Referenz](../../requests.md) (englisch).
