# Fehlersuche

## Logs lesen

Tsundoku schreibt sein Log auf die Standardausgabe, ein Ereignis pro Zeile als `key=value`-Text, dazu eine Zeile für jede HTTP-Anfrage. Mit Docker:

```sh
docker logs tsundoku                 # alles seit dem Start des Containers
docker logs --tail 200 -f tsundoku   # das Ende mitverfolgen
```

Wichtige Ereignisse sind mit `level=WARN` oder `level=ERROR` markiert: das Einrichtungs-Token, fehlgeschlagene und gedrosselte Anmeldungen, fehlgeschlagene Scans und Konvertierungen und Fehler, die den Server stoppen (`tsundoku stopped`). Eine Umgebungsvariable für die Log-Stufe gibt es nicht.

Wenn du um Hilfe bittest, nenne die Version (`docker exec tsundoku tsundoku version`) und die betreffenden Log-Zeilen.

## Der Server startet nicht

Die ersten Zeilen von `docker logs tsundoku` nennen das Problem. Typische Ursachen:

- Eine Umgebungsvariable hat einen falschen Wert, zum Beispiel `TSUNDOKU_SCAN_INTERVAL: invalid duration` oder `TSUNDOKU_PUBLIC_URL: want an http(s) URL like https://books.example.com`. Korrigiere den Wert, siehe [Konfiguration](configuration.md).
- `TSUNDOKU_OIDC_ISSUER` ist gesetzt, aber `TSUNDOKU_OIDC_CLIENT_ID` fehlt.
- Der Datenordner ist nicht beschreibbar (siehe [Dateirechte](#dateirechte)).
- Der Port ist schon belegt: Ändere den veröffentlichten Port in der Compose-Datei.

## Ich habe das Einrichtungs-Token verloren

Es wird bei jedem Start ausgegeben, solange es kein Konto gibt. Starte den Container neu (`docker compose restart tsundoku`) und lies das Log noch einmal. Gibt es schon ein Admin-Konto, existiert kein Token mehr; nimm stattdessen die Befehle unten.

## Ich habe ein Passwort oder einen zweiten Faktor verloren

Auf dem Server, mit dem Benutzernamen der Person:

```sh
docker exec tsundoku tsundoku reset-password <benutzername>   # gibt ein neues Zufallspasswort aus
docker exec tsundoku tsundoku reset-mfa <benutzername>        # entfernt Passkeys, Authenticator-App, Wiederherstellungscodes
```

Andere Admins können dasselbe in der Weboberfläche tun, siehe [Benutzer und Berechtigungen](users.md#passwort-vergessen).

Hast du `TSUNDOKU_OIDC_PASSWORD_LOGIN=false` gesetzt und dein Anbieter ist down, stelle es wieder auf `true` und erstelle den Container neu.

## Passkeys funktionieren nicht

- **Kein HTTPS.** Browser bieten Passkeys nur auf `https://`-Adressen und auf `http://localhost` an. Korrigiere den Proxy: [Reverse-Proxy und HTTPS](reverse-proxy.md).
- **Adresse geändert.** Passkeys sind an den Hostnamen gebunden. Setze `TSUNDOKU_PUBLIC_URL` auf die Adresse, die die Leute tatsächlich öffnen (ohne sie gilt der `Host`-Header jeder Anfrage), und halte sie stabil. Nach einem Wechsel des Hostnamens funktionieren alte Passkeys nicht mehr; nimm das Passwort mit einem Wiederherstellungscode oder lass einen Admin zurücksetzen.
- **Der Proxy versteckt das Schema.** Der Proxy muss `X-Forwarded-Proto: https` senden, sonst hält Tsundoku die Verbindung für unverschlüsseltes HTTP.

## Die Anmeldung wird gedrosselt, oder alle wirken wie ein Benutzer

Nach falschen Passwörtern lässt Tsundoku die Anmeldung warten; ein Konto wird nie dauerhaft gesperrt. Passiert das allen gleichzeitig oder zeigt die Liste der angemeldeten Geräte nur die Adresse deines Proxys, fehlt `TSUNDOKU_TRUSTED_PROXIES` oder ist falsch. Setze es auf Adresse oder Netzwerk des Proxys und starte neu.

## Dateirechte

Tsundoku läuft im Container als unprivilegierter Benutzer (`PUID`/`PGID`, Standard `1000`/`1000`, siehe [Installation](installation.md#als-normaler-benutzer-laufen)). Folgen:

- Dateien, die Tsundoku in **verwalteten** Bibliotheken erzeugt oder verschiebt (Konvertierungen, Umbenennungen, der Ordner `.tsundoku-tmp`), gehören `PUID:PGID`. Setze beide auf den Besitzer deiner Bibliotheksordner. Schreibt es eine vorhandene Datei neu (Zurückschreiben von Metadaten), behält es deren Rechte und Besitzer.
- `/data` wird beim ersten Start automatisch auf `PUID:PGID` umgestellt. Bibliotheks- und Download-Ordner ändert Tsundoku nie; erscheint dort "Permission denied", korrigiere den Besitzer auf dem Host oder ändere `PUID`/`PGID`. Nach einem Update von 0.1.0 sind meist Dateien schuld, die Tsundoku als root geschrieben hat ([Versionshinweise](release-notes.md#020-dezember-2026)).
- Mit Dockers `user:` läuft der Entrypoint nicht als root: Stelle sicher, dass dieser Benutzer `/data` und die Ordner verwalteter Bibliotheken beschreiben kann.
- Bibliotheken im Modus **Nur lesen** brauchen nur Leserechte.
- Rechtefehler stehen im Log und bei Imports am Request als "Keine Berechtigung zum Lesen von ...".

## Scans finden keine Dateien

1. Ist der Ordner wirklich im Container eingehängt? Die Ordnerauswahl der Bibliothek zeigt das Dateisystem des Containers; fehlt dein Ordner dort, stimmt die Volume-Zuordnung nicht.
2. Sieh auf die Bibliothekskarte: **Zuletzt gescannt** und Meldungen wie "Der letzte Scan ist fehlgeschlagen". Fehlt ein Bibliotheksordner oder ist er leer, obwohl Tsundoku noch Bücher dafür kennt (ein nicht eingehängtes Laufwerk), hält der Scan absichtlich an, ohne etwas zu ändern.
3. Versteckte Ordner (mit Punkt am Anfang) und Ordner wie `@eaDir`, `#recycle`, `$RECYCLE.BIN` und `__MACOSX` werden übersprungen.
4. Unterstützt sind EPUB, PDF, MOBI/AZW/AZW3, CBZ, CBR und CB7. Defekte oder DRM-geschützte Dateien erscheinen mit einem Fehler statt mit Cover.
5. Die Ordnerstruktur bestimmt die Reihe, siehe [Erste Schritte](first-steps.md#so-werden-ordner-zu-reihen). Ungewöhnliche Namen können ein Buch in eine unerwartete Reihe legen; die Regeln stehen in der [Referenz](../../scanning.md#from-folders-to-series) (englisch).
6. Ordner zweier Bibliotheken dürfen nicht ineinander liegen.
7. Starte **Scannen** auf der Bibliothekskarte oder **Neu einlesen**, um auch unveränderte Dateien erneut zu lesen. Standardmäßig werden Bibliotheken jede Stunde neu eingelesen (`TSUNDOKU_SCAN_INTERVAL`). Für neue Bände einer einzelnen Serie geht **⋯ > Auf neue Bände prüfen** auf ihrer Seite schneller.
8. In einer Bibliothek im Modus "Nur lesen" bleibt ein gelöschtes Buch verborgen: Tsundoku merkt sich den Pfad, statt die Datei anzufassen.

## Eine Datei liegt im Ordner, lässt sich aber nicht öffnen

Der Band erscheint nicht, und **Auf neue Bände prüfen** meldet eventuell, dass sich eine Datei nicht öffnen lässt. Suche im Log nach `scan: skipping unreadable file` oder `file is listed but cannot be read`; die Zeile nennt den Pfad. Unter Docker Desktop kann das Einhängen des Ordners die Ursache sein: Der Ordner listet die Datei auf, aber das Öffnen scheitert. Das kann sich nach einer Weile von selbst geben, der nächste Scan nimmt den Band dann auf. Sonst hilft eventuell ein Neustart des Containers. Prüfe auch die [Dateirechte](#dateirechte).

## Metadaten kommen nicht an

- Ist für diesen Medientyp ein Anbieter eingeschaltet? **Kontomenü › Verwaltung › Metadaten**. Anbieter mit Schlüssel bleiben aus, bis er eingetragen ist.
- Google Books ohne Schlüssel stößt meist an sein gemeinsames Tageskontingent.
- Amazon und andere Webseiten-Anbieter können vom Shop für Stunden blockiert werden.
- Unklare Treffer warten in der **Prüfliste**, statt übernommen zu werden.
- Der Kasten **Arbeit im Hintergrund** auf der Metadaten-Seite zeigt wartende, erneut versuchte und fehlgeschlagene Aufträge.

## Konvertierungen scheitern

Öffne **Kontomenü › Konvertierungen**, filtere nach **Fehlgeschlagen** und öffne die **Details**: Dort steht das Ende der Werkzeugausgabe. Das Original bleibt bei einem Fehler immer unberührt. Häufige Ursachen: ein sehr großes PDF, das mehr als `TSUNDOKU_CONVERT_TIMEOUT` (Standard 10 Minuten) braucht, eine Bibliothek im Modus "Nur lesen" (dort wird nie konvertiert) oder eine Zieldatei, die schon existiert. Nach dem Beheben der Ursache nutze **Erneut versuchen**.

## Downloads und Importe scheitern

- "Die heruntergeladenen Dateien liegen nicht unter ...": Die Pfadzuordnung zwischen Client und Tsundoku stimmt nicht, siehe [Requests und Downloads](requests.md#3-pfadzuordnung-das-volume-downloads). Vergleiche den Pfad aus der Meldung mit dem, was der **Client** meldet, und mit dem, was der Tsundoku-Container sieht (`docker exec tsundoku ls /downloads`).
- "Keine Berechtigung zum Lesen von ...": Der Download-Ordner ist für Tsundoku nicht lesbar.
- "Keine verwaltete Bibliothek für den Import": Lege unter **Downloads**, **Importieren in** eine **verwaltete** Bibliothek dieser Art an oder wähle sie.
- Prowlarr oder der Client "antwortet nicht": Nutze **Verbindung testen**, prüfe die Adressen aus dem Tsundoku-Container heraus und eine eventuelle Firewall.

## Kobo oder OPDS verbinden sich nicht

- Prüfe, dass die Adresse aus dem Netz des Geräts funktioniert und HTTPS ist, wenn sie außerhalb deines Heimnetzes liegt.
- "400 Request Header Or Cookie Too Large" oder ein 502 bei einem Kobo: Erhöhe die Header-Puffer deines Proxys ([nginx](reverse-proxy.md#nginx)).
- OPDS braucht das **App-Passwort**, nicht das Kontopasswort.
- Ein Gerät sieht nur die Bibliotheken und die Altersgrenze seines Besitzers.

## Wartungsbefehle

| Befehl | Zweck |
|---|---|
| `tsundoku reset-password <benutzername>` | neues Zufallspasswort, meldet den Benutzer überall ab |
| `tsundoku reset-mfa <benutzername>` | entfernt Passkeys, Authenticator-App und Wiederherstellungscodes |
| `tsundoku healthcheck` | endet mit 0, wenn der Server seinen Health-Endpunkt beantwortet (nutzt Docker) |
| `tsundoku version` | gibt die Version aus |
| `tsundoku export-match-corpus [datei]` | schreibt entschiedene Metadaten-Treffer als JSON, für Entwickler ([Details](../../metadata.md#match-corpus-export-and-replay)) |

Führe sie mit `docker exec tsundoku tsundoku <befehl>` aus.
