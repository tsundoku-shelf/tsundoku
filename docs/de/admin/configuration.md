# Konfiguration

Tsundoku wird über Umgebungsvariablen konfiguriert, die einmal beim Start gelesen werden. Ändere sie in deiner `docker-compose.yml` (unter `environment:`) und führe `docker compose up -d` erneut aus. Ein Wert, der nicht verstanden wird, stoppt den Server beim Start mit einer Meldung, die die Variable nennt; schau nach einer Änderung also in `docker logs tsundoku`.

Alles andere (Bibliotheken, Benutzer, Metadaten-Anbieter, Download-Clients) stellst du in der Weboberfläche ein, siehe [unten](#einstellungen-in-der-weboberfläche).

## Server

| Variable | Standard | Bedeutung |
|---|---|---|
| `TSUNDOKU_ADDR` | `:8080` | Adresse, auf der HTTP lauscht. Im Image lässt du sie meist und änderst stattdessen den veröffentlichten Port (`"9090:8080"`). Der eingebaute Health-Check liest sie ebenfalls. |
| `TSUNDOKU_DATA_DIR` | `./data` (`/data` im Image) | Datenbank, `secret.key`, Cover und Caches. Siehe [was in `/data` liegt](installation.md#was-in-data-liegt). |
| `TSUNDOKU_PUBLIC_URL` | keiner | Die Adresse, die die Leute öffnen, zum Beispiel `https://books.example.com` (eine `http`- oder `https`-URL mit Host). Passkeys sind an ihren Hostnamen gebunden; sie legt außerdem die Weiterleitungsadresse für Single Sign-on und die Adressen für Kobo-Geräte fest. |
| `TSUNDOKU_TRUSTED_PROXIES` | keiner | Adressen oder Netzwerke (CIDR) von Reverse-Proxys, durch Komma getrennt, deren `X-Forwarded-For` geglaubt wird, zum Beispiel `172.16.0.0/12`. Siehe [Reverse-Proxy und HTTPS](reverse-proxy.md). |
| `TSUNDOKU_ANDROID_CERT_FINGERPRINTS` | keiner | SHA-256-Fingerprints (`AA:BB:...`, 32 Bytes) der Signaturzertifikate einer selbst gebauten oder geforkten [Android-App](android-app.md), durch Komma getrennt. Sie werden zu den offiziellen in `/.well-known/assetlinks.json` hinzugefügt, und Passkey-Anmeldungen von damit signierten Apps werden angenommen. |
| `TSUNDOKU_ANDROID_PACKAGE` | keiner | Paketname einer geforkten [Android-App](android-app.md), zum Beispiel `com.example.tsundoku`. Sie bekommt in `/.well-known/assetlinks.json` einen eigenen Eintrag neben der offiziellen App. |

## Scannen und Metadaten

| Variable | Standard | Bedeutung |
|---|---|---|
| `TSUNDOKU_SCAN_INTERVAL` | `1h` | Wie oft alle Bibliotheken neu gescannt werden, zum Beispiel `30m` oder `6h`. `0` heißt nur beim Start und auf Anforderung. Eine Einstellung für alle Bibliotheken, nicht pro Bibliothek. |
| `TSUNDOKU_METADATA_REFRESH_INTERVAL` | `168h` (7 Tage) | Wie alt geholte Metadaten werden, bevor sie aktualisiert werden. Erlaubt `24h` und ganze Tage wie `7d`. `0` schaltet die regelmäßige Aktualisierung aus. Siehe [Metadaten](metadata.md). |

## Konvertierung

| Variable | Standard | Bedeutung |
|---|---|---|
| `TSUNDOKU_CONVERT_WORKERS` | `1` | Konvertierungen, die gleichzeitig laufen, 1 bis 32. Sie brauchen viel CPU und Arbeitsspeicher, erhöhe den Wert also mit Bedacht. |
| `TSUNDOKU_CONVERT_TIMEOUT` | `10m` | Längste Laufzeit eines externen Konvertierungswerkzeugs, zum Beispiel `30m` oder `1h`. Große PDFs können mehr brauchen. |

Siehe [Konvertierung und Benennung](conversion.md).

## Geräte

| Variable | Standard | Bedeutung |
|---|---|---|
| `TSUNDOKU_KOBO_STORE_PROXY` | `true` | Store-Anfragen eines Kobo-E-Readers an den echten Kobo-Store weiterreichen. `false` oder `0` heißt: Tsundoku kontaktiert Kobo nie. Siehe [Geräte](devices.md). |

## Vorlesen

| Variable | Standard | Bedeutung |
|---|---|---|
| `TSUNDOKU_VOICE_URL` | keine (aus) | Adresse des optionalen Sprachdienstes, zum Beispiel `http://voice:8000`. |
| `TSUNDOKU_VOICE_KEY` | keine | Token des Sprachdienstes (dessen `VOICE_API_KEY`). |
| `TSUNDOKU_VOICE_CACHE_MB` | `2048` | Größengrenze des gespeicherten Audios in MB. `0` speichert nichts. |

Siehe [Vorlesen mit Server-Stimmen](read-aloud.md).

## Wörterbücher im Reader

Nur nötig, wenn du die Wörterbuchdateien selbst bereitstellst, etwa für einen Server ohne Internet. Die Sprachen sind `DE` und `EN`.

| Variable | Standard | Bedeutung |
|---|---|---|
| `TSUNDOKU_DICTIONARY_URL_DE`, `TSUNDOKU_DICTIONARY_URL_EN` | kaikki.org-Dumps | Woher das Wörterbuch der Sprache geladen wird: eine `http(s)://`-Adresse oder ein `file://`-Pfad. |
| `TSUNDOKU_WORDFREQ_URL_DE`, `TSUNDOKU_WORDFREQ_URL_EN` | Wordfreq-Listen auf GitHub | Woher die Worthäufigkeitsliste für die Worthinweise im Reader beim Installieren eines Wörterbuchs geladen wird. Gleiche Formate. |
| `TSUNDOKU_HINTS_URL_DE`, `TSUNDOKU_HINTS_URL_EN` | Dateien von `tsundoku-dictionaries` auf GitHub | Woher die Annotationen für die Worthinweise (Schwierigkeitsstufe und Kurzerklärung je Bedeutung) beim Installieren eines Wörterbuchs geladen werden. `http(s)://` oder `file://`, eine JSONL-Datei, gzip-komprimiert oder nicht. |

Details in der [Wörterbuch-Referenz](../../dictionary.md) (englisch).

## Single Sign-on (OpenID Connect)

Sobald `TSUNDOKU_OIDC_ISSUER` gesetzt ist, ist Single Sign-on an. Dann ist `TSUNDOKU_OIDC_CLIENT_ID` Pflicht, sonst startet der Server nicht. Die Einrichtung steht in [Anmeldung und Sicherheit](sign-in.md#single-sign-on-openid-connect).

| Variable | Standard | Bedeutung |
|---|---|---|
| `TSUNDOKU_OIDC_ISSUER` | keiner | Issuer-URL deines Anbieters. |
| `TSUNDOKU_OIDC_CLIENT_ID` | keiner | Beim Anbieter registrierte Client-ID. Pflicht zusammen mit dem Issuer. |
| `TSUNDOKU_OIDC_CLIENT_SECRET` | keiner | Client-Secret. Leer lassen für einen öffentlichen Client; PKCE wird immer genutzt. |
| `TSUNDOKU_OIDC_NAME` | `SSO` | Name auf dem Anmelde-Button ("Mit ... anmelden"). |
| `TSUNDOKU_OIDC_SCOPES` | `openid profile email groups` | Angeforderte Scopes, durch Leerzeichen oder Komma getrennt. |
| `TSUNDOKU_OIDC_AUTO_REGISTER` | `true` | Beim ersten Anmelden automatisch ein Konto anlegen. `false`: Ein Admin legt die Konten vorher an. |
| `TSUNDOKU_OIDC_GROUPS_CLAIM` | `groups` | Name des Claims, der die Gruppen einer Person enthält. |
| `TSUNDOKU_OIDC_ADMIN_GROUP` | keiner | Mitglieder dieser Gruppe werden Admins. |
| `TSUNDOKU_OIDC_LIBRARIAN_GROUP` | keiner | Mitglieder dieser Gruppe werden Bibliothekare. |
| `TSUNDOKU_OIDC_PASSWORD_LOGIN` | `true` | `false` blendet die Anmeldung mit Passwort aus und lehnt sie ab (nur Single Sign-on und Passkeys). |
| `TSUNDOKU_OIDC_SESSION_HOURS` | `24` | Maximale Lebensdauer in Stunden von Sitzungen, die per Single Sign-on entstehen (positive ganze Zahl). Danach meldet sich die Person erneut beim Anbieter an. |

Boolesche Variablen akzeptieren `true`/`false` (auch `1`/`0`, `t`/`f`).

## Variablen, die du nicht anfassen musst

| Variable | Im Image | Bedeutung |
|---|---|---|
| `QT_QPA_PLATFORM` | `offscreen` | Sagt Calibre, dass es keine Anzeige gibt. Tsundoku setzt sie für Calibre selbst, falls sie leer ist. |

Eine Variable für die Log-Stufe gibt es nicht, siehe [Fehlersuche](troubleshooting.md#logs-lesen).

## Einstellungen in der Weboberfläche

Du erreichst sie über das Avatar-Menü (**Kontomenü**), als Admin unter **Verwaltung**:

| Wo | Was du dort einstellst |
|---|---|
| **Kontomenü › Verwaltung › Benutzer** | Konten, Rollen, Bibliothekszugriff, Altersgrenzen, Freigabe von Requests ([Benutzer](users.md)) |
| **Kontomenü › Verwaltung › Bibliotheken** | Ordner, Inhaltsart, Modus, Format, Benennung ([Erste Schritte](first-steps.md), [Konvertierung](conversion.md)) |
| **Kontomenü › Verwaltung › Metadaten** | Anbieter, API-Schlüssel, Reihenfolge, Prüfliste, Zurückschreiben ([Metadaten](metadata.md)) |
| **Kontomenü › Verwaltung › Wörterbücher** | Offline-Wörterbücher installieren |
| **Kontomenü › Verwaltung › Downloads** | Prowlarr, Download-Clients, Ziel der Importe ([Requests](requests.md)) |
| **Kontomenü › Mein Konto** | dein eigenes Passwort, Passkeys, Authenticator-App, Geräte und App-Passwörter ([Anmeldung](sign-in.md), [Geräte](devices.md)) |
| **Kontomenü › Konvertierungen** | der Konvertierungsverlauf (Bibliothekare und Admins) |
