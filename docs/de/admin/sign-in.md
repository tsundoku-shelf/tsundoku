# Anmeldung und Sicherheit

Diese Seite erklärt, was du als Admin über Passkeys, Zwei-Schritt-Anmeldung, Single Sign-on (OpenID Connect) und App-Passwörter wissen musst. Die vollständige technische Beschreibung steht in der [Authentifizierungs-Referenz](../../authentication.md) (englisch).

## Passwörter

Jedes Passwort (auch das, das du für jemand anderen setzt) braucht mindestens 12 Zeichen, darf nicht dem Benutzernamen entsprechen oder "tsundoku" enthalten und braucht mindestens vier verschiedene Zeichen. Weitere Zusammensetzungsregeln gibt es nicht. Nach mehreren falschen Passwörtern lässt Tsundoku die Anmeldung warten, mit jedem Fehlversuch länger (ein Konto wird nie dauerhaft gesperrt). Sitzungen laufen nach 30 Tagen ohne Nutzung ab (nach 12 Stunden, wenn "Auf diesem Gerät angemeldet bleiben" aus war).

## Passkeys und Zwei-Schritt-Anmeldung

Jede Person richtet das für sich selbst ein, unter **Kontomenü › Mein Konto › Sicherheit** (**Anmeldung und Sicherheit**). Du verwaltest sie nicht, solltest aber wissen, wie sie sich verhalten:

- **Passkeys** melden mit Fingerabdruck, Gesicht, Geräte-PIN oder Sicherheitsschlüssel an. Sie funktionieren allein oder als zweiter Schritt nach dem Passwort.
- **Authenticator-App** (TOTP, 6 Stellen) per QR-Code.
- **Wiederherstellungscodes**: 10 Einmalcodes, mit dem ersten zweiten Faktor erzeugt und nur einmal angezeigt.
- Sobald eine Person einen Passkey oder eine Authenticator-App hat, reicht ein Passwort allein nicht mehr zur Anmeldung. Änderungen an diesen Faktoren brauchen das aktuelle Passwort.

Was du bereitstellen musst:

1. **HTTPS.** Passkeys funktionieren nur auf `https://`-Adressen (und `http://localhost`). Siehe [Reverse-Proxy und HTTPS](reverse-proxy.md).
2. **Eine feste Adresse.** Setze `TSUNDOKU_PUBLIC_URL` (zum Beispiel `https://books.example.com`). Passkeys sind an den Hostnamen gebunden: Ein Passkey von einem Hostnamen funktioniert nicht unter einem anderen, und ein späterer Wechsel des Hostnamens macht alle vorhandenen Passkeys unbrauchbar. Wer sich auf einen Passkey verlassen hat, braucht dann einen Wiederherstellungscode oder ein Zurücksetzen durch einen Admin.

Wenn jemand ausgesperrt ist, findest du das Zurücksetzen unter [Benutzer und Berechtigungen](users.md#zweiten-faktor-verloren).

Für Passkeys in der [Android-App](android-app.md) muss außerdem `/.well-known/assetlinks.json` bei Tsundoku ankommen.

## Single Sign-on (OpenID Connect)

Tsundoku kann Leute über einen OpenID-Connect-Anbieter wie Authelia, Authentik, Keycloak, Pocket ID, Zitadel oder Kanidm anmelden. Die Anmeldeseite zeigt dann neben dem Passwortformular einen Button **Mit ... anmelden**.

### Schritt für Schritt mit beliebigem Anbieter

1. Setze zuerst `TSUNDOKU_PUBLIC_URL` auf deine öffentliche Adresse. Sie legt die Weiterleitungsadresse fest, die Tsundoku dem Anbieter schickt.
2. Registriere Tsundoku beim Anbieter als **vertraulichen Client** (confidential) mit dem **Authorization-Code-Flow** und **PKCE (S256)**.
3. Als Redirect-URI trägst du deine Adresse gefolgt von `/api/v1/auth/oidc/callback` ein, zum Beispiel:

   ```
   https://books.example.com/api/v1/auth/oidc/callback
   ```

4. Erlaube die Scopes `openid profile email groups` (`groups` brauchst du nur für Rollen über Gruppen).
5. Notiere **Issuer-URL**, **Client-ID** und **Client-Secret**.
6. Trage sie in die Compose-Datei ein und erstelle den Container neu:

   ```yaml
   environment:
     TSUNDOKU_PUBLIC_URL: https://books.example.com
     TSUNDOKU_OIDC_ISSUER: https://auth.example.com
     TSUNDOKU_OIDC_CLIENT_ID: tsundoku
     TSUNDOKU_OIDC_CLIENT_SECRET: change-me
     TSUNDOKU_OIDC_NAME: Authelia        # Beschriftung des Buttons
   ```

7. Öffne die Anmeldeseite: Der Button erscheint. Die erste Anmeldung einer Person legt ein Leser-Konto an (außer du hast `TSUNDOKU_OIDC_AUTO_REGISTER` ausgeschaltet). Ihre Bibliotheken weist du unter [Benutzer](users.md) zu.

Alle Variablen stehen in der [Konfiguration](configuration.md#single-sign-on-openid-connect).

### Wie Konten zugeordnet werden

- Ein Konto beim Anbieter wird über Issuer und `sub` erkannt, nie über E-Mail-Adresse oder Namen. Niemand kann also ein Konto übernehmen, indem er beim Anbieter einen passenden Namen wählt.
- **Vorhandene Benutzer** verknüpfen ihr Anbieter-Konto unter **Kontomenü › Mein Konto** (**Verknüpfte Konten**, **... -Konto verknüpfen**). Dafür brauchen sie ihr aktuelles Passwort.
- Mit `TSUNDOKU_OIDC_AUTO_REGISTER=false` legst du das Konto zuerst an (siehe [Benutzer](users.md)); die Person meldet sich dann normal an und verknüpft das Anbieter-Konto.
- Rollen: Setze `TSUNDOKU_OIDC_ADMIN_GROUP` und/oder `TSUNDOKU_OIDC_LIBRARIAN_GROUP`, dann folgt die Rolle bei jeder Anmeldung den Gruppen des Anbieters (der letzte Admin wird nie herabgestuft). Ohne sie verwaltest du die Rollen in Tsundoku.
- Anmeldungen über den Anbieter überspringen den eigenen zweiten Faktor von Tsundoku bewusst; dafür ist der Anbieter zuständig (richte MFA dort ein).
- Sitzungen, die über den Anbieter entstehen, laufen nach höchstens `TSUNDOKU_OIDC_SESSION_HOURS` Stunden ab (Standard 24), unabhängig von "Angemeldet bleiben". Danach muss sich die Person erneut beim Anbieter anmelden; dabei werden Sperrstatus und, mit Gruppen, die Rolle neu geprüft. Dieselbe Grenze gilt für Passkey-Anmeldungen von Konten ohne Passwort, die mit dem Anbieter verknüpft sind, damit ein Passkey einen Entzug beim Anbieter nicht überdauert.
- Ein Entzug beim Anbieter wirkt daher nach spätestens dieser Zeit. Um den Zugang sofort zu beenden, sperre den Benutzer zusätzlich in Tsundoku; das beendet seine Sitzungen und blockiert seine App-Passwörter. App-Passwörter (OPDS, Kobo) und in Tsundoku angelegte Passkeys kontrolliert der Anbieter nicht; bei einem Benutzer, der aktiv bleibt, widerrufst du sie in Tsundoku.
- Konten ohne Passwort können unter **Mein Konto** eines festlegen, ein guter Notausgang.
- Single Sign-on kann das **erste** Konto nicht anlegen; dafür braucht es das [Einrichtungs-Token](first-steps.md).

> **Warnung:** `TSUNDOKU_OIDC_PASSWORD_LOGIN=false` blendet die Anmeldung mit Passwort aus und lehnt sie ab. Ist der Anbieter down, kann sich niemand anmelden. Lass es auf `true`, bis Single Sign-on läuft, und stelle es auf `true` zurück, wenn du ausgesperrt bist.

### Authelia

Registriere einen Client in der Authelia-Konfiguration (das Secret hashen, wie Authelia es verlangt):

```yaml
identity_providers:
  oidc:
    clients:
      - client_id: tsundoku
        client_name: Tsundoku
        client_secret: '$pbkdf2-sha512$...'   # Hash von TSUNDOKU_OIDC_CLIENT_SECRET
        authorization_policy: two_factor
        require_pkce: true
        pkce_challenge_method: S256
        redirect_uris: [https://books.example.com/api/v1/auth/oidc/callback]
        scopes: [openid, profile, email, groups]
        token_endpoint_auth_method: client_secret_basic
```

Issuer: `https://auth.example.com`.

### Authentik

Lege einen *OAuth2/OpenID Provider* an (confidential, Redirect-URI wie oben, Signing Key gesetzt) und eine Application mit dem Slug `tsundoku`. Für Rollen über Gruppen ergänzt du das Scope-Mapping für Gruppen. Issuer: `https://authentik.example.com/application/o/tsundoku`.

### Keycloak

Lege einen OpenID-Connect-Client `tsundoku` an: *Client authentication* an, nur *Standard flow*, Redirect-URI wie oben und *PKCE method* S256 in den erweiterten Einstellungen. Für Rollen über Gruppen ergänzt du einen *Group Membership*-Mapper mit dem Token-Claim-Namen `groups` und *Full group path* aus. Issuer: `https://keycloak.example.com/realms/<realm>`.

## App-Passwörter für OPDS und Kobo

E-Reader und Lese-Apps beherrschen keine Passkeys, Zwei-Schritt-Codes oder Single Sign-on. Jede Person legt deshalb pro Gerät ein eigenes Passwort an:

1. **Kontomenü › Mein Konto › Geräte** (**Lese-Apps und E-Reader**), dann **Gerät hinzufügen**.
2. Wähle die Art (**Lese-App (OPDS)** oder **Kobo-E-Reader**), vergib einen Namen und beschränke bei einem Kobo optional die Bibliotheken.
3. **Erstellen** und das Passwort kopieren. Es wird nur einmal angezeigt, gespeichert wird nur ein Hash. Ein verlorenes Passwort lässt sich nicht wiederherstellen: widerrufen und ein neues erstellen.

Für dich als Admin:

- App-Passwörter funktionieren nur für OPDS oder Kobo-Sync und nie zum Anmelden in der Weboberfläche. Sie haben dieselben Rechte wie ihr Besitzer (Bibliotheken, Altersgrenze).
- App-Passwörter anderer Leute kannst du weder auflisten noch widerrufen. Ein deaktiviertes oder gelöschtes Konto stoppt sie (siehe [Benutzer](users.md)).
- Fehlversuche werden wie bei der Passwort-Anmeldung gedrosselt. Jede Person kann höchstens 50 haben.
- Nutze immer HTTPS: OPDS schickt die Zugangsdaten bei jeder Anfrage mit, und ein Kobo-Passwort ist Teil der Adresse.

Die serverseitige Einrichtung von beidem steht unter [Geräte](devices.md).
