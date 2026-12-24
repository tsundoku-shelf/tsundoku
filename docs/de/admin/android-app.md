# Android-App

Tsundoku hat eine offizielle Android-App. Sie zeigt deinen Server in ihrer eigenen Webansicht (Android System WebView, Version 111 oder neuer; Chrome ist nicht nötig). Eine App passt zu jedem Server; jede Person gibt beim ersten Start die Adresse deines Servers ein (die Seite für Nutzer ist [Android-App](../user/android-app.md)).

Dein Server kann erklären, dass er der App vertraut, mit einer Datei, `/.well-known/assetlinks.json` (Digital Asset Links). Tsundoku liefert diese Datei selbst aus, mit Paketnamen und Signaturzertifikaten der offiziellen App. Für die offizielle App musst du nichts einstellen. Die Datei wird gebraucht für:

- **Passkeys in der App.** Der Server muss außerdem eine Version mit dieser Funktion sein. Ohne die Datei funktioniert die Anmeldung mit Passwort weiterhin.
- **App-Versionen 1.x**, die die Seite in Chrome zeigen: Ohne die Datei sind sie nicht im Vollbild.

## Single Sign-on in der App

Eine Anmeldung über OpenID Connect öffnet sich in der App. Anbieter, die eingebettete Webansichten ablehnen (Google tut das), funktionieren dort nicht; dann meldet man sich mit Passwort oder Passkey an.

## Was du bereitstellen musst

- **HTTPS mit gültigem Zertifikat.** Android und Chrome prüfen keine Server über reines HTTP oder mit selbst signierten Zertifikaten.
- **Einen Reverse-Proxy, der `/.well-known/assetlinks.json` an Tsundoku weitergibt.** Fange diesen Pfad nicht ab und schreibe ihn nicht um. Liefert eine andere Anwendung auf demselben Host `/.well-known/` aus (zum Beispiel für die Zertifikatsprüfung), leite nur `/.well-known/assetlinks.json` an Tsundoku weiter. Siehe [Reverse-Proxy und HTTPS](reverse-proxy.md).

## Prüfen, ob es klappt

```sh
curl -i https://books.example.com/.well-known/assetlinks.json
```

Die Antwort sollte `200` mit `Content-Type: application/json` sein und eine Liste mit dem Paket `io.github.tsundoku_shelf.tsundoku` und seinen Fingerprints enthalten. Ein `404` von Tsundoku heißt, dass diese Version noch keine Fingerprints kennt; die Seite einer anderen Anwendung heißt, dass der Proxy den Pfad nicht weitergibt.

Google bietet ein Prüfwerkzeug, das [Digital Asset Links Tool](https://developers.google.com/digital-asset-links/tools/generator): Gib deine Domain, den Paketnamen und einen Fingerprint ein, dann sagt es dir, ob die Verknüpfung gültig ist.

## Selbst gebaute Apps und Forks

Baust du die App selbst oder veröffentlichst einen Fork mit eigenem Paketnamen und eigenem Signaturschlüssel, sag das dem Server:

| Variable | Bedeutung |
|---|---|
| `TSUNDOKU_ANDROID_CERT_FINGERPRINTS` | SHA-256-Fingerprints deiner Signaturzertifikate, durch Komma getrennt, zum Beispiel `AA:BB:...:FF` (32 Bytes, Groß- oder Kleinschreibung). |
| `TSUNDOKU_ANDROID_PACKAGE` | Der Paketname deiner App, zum Beispiel `com.example.tsundoku`. Optional, wenn deine App den offiziellen Paketnamen behält. |

Die Fingerprints kommen zu den offiziellen hinzu. Der Server nimmt auch Passkey-Anmeldungen von Apps an, die damit signiert sind. Mit `TSUNDOKU_ANDROID_PACKAGE` bekommt die Datei einen zweiten Eintrag für dein Paket mit denselben Fingerprints; der offizielle Eintrag bleibt. Beide Variablen stehen auch unter [Konfiguration](configuration.md).

Den Fingerprint eines Keystores bekommst du mit:

```sh
keytool -list -v -keystore my-release.jks
```

oder aus einer gebauten App mit:

```sh
apksigner verify --print-certs app-release.apk
```

Nimm die Zeile `SHA-256`. Veröffentlichst du über Google Play mit Play App Signing, nimm den Fingerprint des App-Signaturschlüssels aus der Play Console (**Testen und veröffentlichen › App-Signatur**) und ergänze den Upload-Schlüssel, wenn du auch damit signierte Builds installierst.

## Änderungen kommen nicht an

Android und Chrome speichern die Prüfung auf dem Handy zwischen. Hast du die Einrichtung geändert, lösche die Daten der App (**Einstellungen › Apps › Tsundoku › Speicher**) oder installiere sie neu und starte sie dann wieder. Gehen Passkeys weiter nicht, prüfe die Datei wie oben mit `curl`.
