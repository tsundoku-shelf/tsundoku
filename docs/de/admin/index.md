# Admin-Handbuch

Dieses Handbuch richtet sich an alle, die einen Tsundoku-Server betreiben: installieren, mit den eigenen Dateien verbinden, Leute hinzufügen und den Server gesund halten. Es ist aufgabenorientiert ("Wie mache ich ...?"). Für die Details hinter einer Funktion verweist es auf die technische [Referenz](../../library.md), statt sie zu wiederholen (die Referenz ist auf Englisch). Wenn du nur lesen willst, schau ins [Benutzerhandbuch](../user/index.md).

## Was ein Admin macht

- Den Container installieren und aktualisieren und per HTTPS erreichbar machen.
- Bibliotheken anlegen (die Ordner mit deinen Büchern, Manga und Comics) und festlegen, ob Tsundoku die Dateien darin verändern darf.
- Konten anlegen und festlegen, wer welche Bibliothek sieht.
- Metadaten-Anbieter einschalten und bei Bedarf Konvertierung, Requests, Kobo-Sync und Single Sign-on einrichten.
- Den Server sichern.

Die meisten Einstellungen für den Alltag findest du in der Weboberfläche unter **Kontomenü › Verwaltung**. Einstellungen, die den Server selbst betreffen (Adressen, Intervalle, Single Sign-on), sind Umgebungsvariablen, siehe [Konfiguration](configuration.md).

## Der Weg durch dieses Handbuch

| Schritt | Seite |
|---|---|
| 1. In Betrieb nehmen | [Installation](installation.md) |
| 2. Per HTTPS erreichbar machen | [Reverse-Proxy und HTTPS](reverse-proxy.md) |
| 3. Eine Einstellung nachschlagen | [Konfiguration](configuration.md) |
| 4. Admin und erste Bibliotheken anlegen | [Erste Schritte](first-steps.md) |
| 5. Leute hinzufügen | [Benutzer und Berechtigungen](users.md) |
| 6. Passkeys, Zwei-Schritt-Anmeldung, Single Sign-on | [Anmeldung und Sicherheit](sign-in.md) |
| 7. Cover, Zusammenfassungen, Reihen | [Metadaten](metadata.md) |
| 8. Ein Format, aufgeräumte Namen | [Konvertierung und Benennung](conversion.md) |
| 9. Nutzer Titel anfragen lassen | [Requests und Downloads](requests.md) |
| 10. E-Reader und Lese-Apps | [Geräte: Kobo und OPDS](devices.md) |
| Optional: natürliche Stimmen, die vorlesen | [Vorlesen mit Server-Stimmen](read-aloud.md) |
| 11. Auf der sicheren Seite sein | [Backup und Updates](backup-and-updates.md) |
| Was sich in einer Version geändert hat | [Versionshinweise](release-notes.md) |
| Wenn etwas nicht klappt | [Fehlersuche](troubleshooting.md) |

## Voraussetzungen

- **Docker** mit Compose, auf `linux/amd64` oder `linux/arm64` (Raspberry Pi 4/5 und Apple-Silicon-Rechner funktionieren). Ohne Docker kannst du [aus dem Quellcode bauen](installation.md#aus-dem-quellcode-bauen).
- **Speicherplatz** für den Datenordner (Datenbank, Cover und Caches) und für deine Bibliothek. Einige Caches sind auf je 2 GB begrenzt (Kobo-`kepub`-Dateien, Comic-Seiten und, mit dem [Sprachdienst](read-aloud.md), vorgelesenes Audio). Wenn du Dateien konvertierst, werden die Originale standardmäßig eine Weile aufbewahrt, siehe [Konvertierung und Benennung](conversion.md#originale-behalten).
- **CPU und Arbeitsspeicher** brauchst du vor allem für Konvertierungen, der aufwendigste Teil. Tsundoku führt jeweils eine Konvertierung aus, solange du `TSUNDOKU_CONVERT_WORKERS` nicht erhöhst.
- **Einen aktuellen Browser.** Passkeys und die installierbare App brauchen HTTPS (`localhost` ist die Ausnahme).

### Was im Image steckt

Eine Go-Binärdatei mit der Web-App darin, dazu diese Programme aus dem Debian-Basisimage:

| Werkzeug | Wofür |
|---|---|
| Calibre (`ebook-convert`) | MOBI-, AZW3- und PDF-Bücher in EPUB umwandeln |
| MuPDF (`mutool`) | PDF-Cover und Seitenzahlen, PDFs zu CBZ rendern |
| `tini` | Init-Prozess des Containers |
| `7z` (p7zip) und `unar` | installiert, aber Tsundoku liest RAR- und 7z-Archive selbst in reinem Go und ruft sie nicht auf |

Die Umwandlung ins Kobo-Format KEPUB ([kepubify](https://github.com/pgaskin/kepubify)) steckt in der Binärdatei. Ein Health-Check (`tsundoku healthcheck`) gehört zum Image, sodass `docker ps` anzeigt, ob der Server antwortet.
