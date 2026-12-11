# Benutzer und Berechtigungen

Admins verwalten Konten unter **Kontomenü › Verwaltung › Benutzer**. Die Seite listet jedes Konto mit Rolle, letzter Anmeldung und Markierungen für deaktivierte Konten und Konten mit Zwei-Schritt-Anmeldung (**2FA**).

## Rollen

| Rolle | Darf |
|---|---|
| **Admin** | Alles, auch Benutzer, Einstellungen und Bibliotheken. Sieht alle Bibliotheken und Inhalte sowie die Serverpfade. |
| **Bibliothekar** (*Librarian*) | Metadaten bearbeiten, Treffer prüfen, Requests freigeben und ablehnen, Scans, Konvertierungen und **Ordnen** starten und Bücher verwalten, in den ihm zugewiesenen Bibliotheken. Sieht Dateipfade. |
| **Leser** (*Reader*) | Lesen, Fortschritt festhalten und Requests stellen, in den ihm zugewiesenen Bibliotheken. |

Nur Admins können Bibliotheken anlegen und entfernen, Metadaten-Anbieter ein- und ausschalten, Prowlarr und Download-Clients einrichten und Benutzer verwalten. Was ein Benutzer nicht sehen darf, antwortet mit "nicht gefunden", als gäbe es es nicht.

## Einen Benutzer anlegen

Es gibt keine Einladungen oder Anmeldelinks: Du legst das Konto an und gibst das Passwort weiter.

1. Wähle **Benutzer anlegen**.
2. Gib **Benutzername**, optional **Anzeigename**, **Passwort** (mindestens 12 Zeichen) und eine **Rolle** an.
3. Hake unter **Bibliotheken** die Bibliotheken an, die die Person sehen darf. Ein neues Konto sieht keine Bibliothek, bis du eine zuweist. (Admins sehen immer alles.)
4. Setze bei Bedarf eine Altersgrenze, die Freigabe von Requests und so weiter (unten) und wähle **Speichern**.

Sag der Person, dass sie das Passwort unter **Kontomenü › Mein Konto** ändern soll. Dort kann sie auch einen Passkey oder eine Authenticator-App hinzufügen, siehe [Anmeldung und Sicherheit](sign-in.md).

Mit Single Sign-on können Konten beim ersten Anmelden automatisch entstehen (Rolle Leser, keine Bibliotheken); die Bibliotheken weist du trotzdem selbst zu, siehe [Anmeldung und Sicherheit](sign-in.md#single-sign-on-openid-connect).

## Einstellungen pro Benutzer

Wähle neben dem Benutzer **Bearbeiten**.

| Einstellung | Bedeutung |
|---|---|
| **Bibliotheken** | Die Bibliotheken, die der Benutzer sehen darf. Das gilt überall: Regale, Suche, OPDS, Kobo-Sync und Requests. |
| **Altersgrenze** | Schalte **Nur Inhalte bis zu einer Altersfreigabe zeigen** ein und lege die **Höchste Altersfreigabe** fest (0 bis 21). Inhalte darüber werden ausgeblendet. |
| **Auch Inhalte ohne Altersfreigabe zeigen** | Standardmäßig aus: Für einen Benutzer mit Altersgrenze bleiben Inhalte ohne Freigabe verborgen. |
| **Requests ohne Freigabe** | Damit gehen die Requests dieses Benutzers direkt in die Suche. Ohne sie muss ein Bibliothekar oder Admin sie erst freigeben. Bibliothekare und Admins brauchen nie eine Freigabe. Siehe [Requests und Downloads](requests.md). |
| **Konto deaktiviert (keine Anmeldung möglich)** | Sperrt das Konto, beendet seine Sitzungen und stoppt seine App-Passwörter. Das eigene Konto kannst du nicht deaktivieren. |

### Woher Altersfreigaben kommen

Die Freigabe wird aus `ComicInfo.xml`, OPF-Metadaten oder `series.nfo` gelesen und ist Freitext. Tsundoku nimmt das Mindestalter aus einer Zahl darin (`16`, `16+`, `FSK 16`, `PEGI 12`, `Mature 17+`) oder aus Wörtern wie `Everyone`, `Teen`, `Mature`, `Adult`. Eine Reihe ohne eigene Freigabe übernimmt die höchste ihrer Bände. Details (englisch): [Authentication, age ratings](../../authentication.md#age-ratings).

## Passwort vergessen

Gib im Bearbeiten-Dialog des Benutzers ein **Neues Passwort** ein und wähle **Passwort setzen**. Der Benutzer wird überall abgemeldet.

Hast du das Passwort des einzigen Admins verloren, nutze die Kommandozeile auf dem Server:

```sh
docker exec tsundoku tsundoku reset-password <benutzername>
```

Das gibt ein neues Zufallspasswort aus und beendet alle Sitzungen dieses Benutzers. Ändere es nach der Anmeldung.

## Zweiten Faktor verloren

Hat jemand Passkeys und Authenticator-App verloren und keine Wiederherstellungscodes mehr, öffne den Bearbeiten-Dialog und wähle **Zwei-Schritt-Anmeldung zurücksetzen**. Das entfernt alle Passkeys, die Authenticator-App und die Wiederherstellungscodes, danach reicht wieder das Passwort. Oder auf dem Server:

```sh
docker exec tsundoku tsundoku reset-mfa <benutzername>
```

Ein Zurücksetzen in der Weboberfläche steht im Server-Log.

## Einen Benutzer löschen

**Benutzer löschen** im Bearbeiten-Dialog entfernt das Konto mit Lesefortschritt und Einstellungen. Das lässt sich nicht rückgängig machen. Das eigene Konto kannst du nicht löschen. Überlege dir erst **Konto deaktiviert**, wenn du jemanden nur aussperren willst.
