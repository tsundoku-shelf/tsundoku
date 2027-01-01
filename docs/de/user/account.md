# Dein Konto

Öffne das Kontomenü (dein Avatar oben rechts) und wähle **Mein Konto**. Die Seite hat vier Bereiche: **Profil**, **Passwort**, **Sicherheit** und **Geräte**.

## Profil

- **Avatar**: Wähle **Avatar ändern**. Nimm deine Initialen, eines der Motive (ein offenes Buch, einen Bücherstapel, eine Lesebrille, eine Teetasse, eine Katze und mehr) oder lade ein eigenes Bild hoch. Ein Bild darf PNG, JPEG oder WebP sein, bis 5 MB groß, und wird quadratisch zugeschnitten. Die Motive passen sich dem Theme an.
- **Anzeigename**: So sehen dich andere in Tsundoku. Ändere ihn und wähle **Speichern**.
- **Benutzername**: Der Name, mit dem du dich anmeldest. Er wird zur Orientierung angezeigt.

### Darstellung

Unter **Darstellung** wählst du das Theme (**Papier** oder **Tusche**; Tusche hat drei **Farben**: **Schwarz-Weiß**, **Farbtupfer**, **Holzschnitt**) und **Hell oder dunkel** (**Hell**, **Dunkel**, **System**). Es gilt für dein Konto auf allen Geräten. Siehe [Erste Schritte](getting-started.md#theme-und-farbmodus).

### Regal

Unter **Regal** stellt **Bücher einer Serie gleich hoch** alle Bände einer Buchserie im Regal gleich hoch dar. Standardmäßig ist das aus: Die Rücken sind dann leicht unterschiedlich hoch. Manga und Comics sind immer gleich hoch. Es gilt für dein Konto auf allen Geräten.

### Sprache

Die Karte **Sprache** legt die Sprache der App fest: **Automatisch (Browser)**, **English** oder **Deutsch**.

## Passwort

1. Öffne den Bereich **Passwort**.
2. Gib dein **Aktuelles Passwort**, dein **Neues Passwort** ein und wiederhole es unter **Passwort wiederholen**.
3. Wähle **Passwort ändern**.

Dein Admin legt eine Mindestlänge fest. Das Formular zeigt sie an und schlägt eine Passphrase aus ein paar Wörtern vor, die man sich leicht merkt. Nach dem Ändern bleibst du nur auf diesem Gerät angemeldet: Alle anderen Geräte werden abgemeldet.

Meldest du dich über Single Sign-on an, hat dein Konto vielleicht kein Passwort. Mit **Passwort festlegen** kannst du eins setzen, zum Beispiel für den Tag, an dem der Anmeldedienst ausfällt.

## Sicherheit

Der Bereich **Sicherheit** macht dein Konto schwerer angreifbar. Sobald du einen Passkey oder eine Authenticator-App hast, reicht ein Passwort allein nicht mehr zur Anmeldung: Tsundoku fragt nach einem zweiten Schritt. Eine Methode hinzuzufügen oder zu entfernen verlangt dein aktuelles Passwort.

### Passkeys

Mit einem Passkey meldest du dich mit Fingerabdruck, Gesicht oder Geräte-PIN an, ohne ein Passwort zu tippen. Passkeys lassen sich nicht abfischen.

1. Wähle in **Sicherheit** unter **Passkeys** den Knopf **Passkey hinzufügen**.
2. Gib ihm einen **Namen**, damit du deine Passkeys auseinanderhältst, zum Beispiel „iPhone“ oder „YubiKey“.
3. Wähle **Passkey erstellen** und bestätige mit deinem Gerät.

Jeder Passkey zeigt, wann er hinzugefügt und zuletzt benutzt wurde. Entfernen kannst du ihn über seinen Entfernen-Knopf. Passkeys brauchen eine sichere Verbindung (HTTPS) und einen Browser, der sie unterstützt; sonst weist die Seite darauf hin. Ein Passkey, der für eine Serveradresse erstellt wurde, funktioniert nicht unter einer anderen.

Auf der Anmeldeseite nutzt du **Mit Passkey anmelden**. Er funktioniert auch als zweiter Schritt nach dem Passwort.

### Authenticator-App

Eine App wie Aegis, 2FAS, Google Authenticator oder dein Passwortmanager erzeugt 6-stellige Codes.

1. Wähle unter **Authenticator-App** den Knopf **Einrichten**.
2. Scanne den QR-Code mit deiner App oder gib den Schlüssel von Hand ein.
3. Gib den Code ein, den die App anzeigt, und wähle **Aktivieren**.

Ab jetzt fragt die Anmeldung mit Passwort nach einem Code. Zum Beenden wähle **Ausschalten**.

### Wiederherstellungscodes

Verlierst du deine Passkeys und die Authenticator-App, kommst du mit einem Wiederherstellungscode wieder hinein. Du erhältst 10 Codes, wenn du den ersten zweiten Schritt einschaltest.

- Jeder Code funktioniert **einmal**. Sie werden nur in diesem Moment angezeigt, wähle **Ich habe sie gespeichert** also erst, wenn du sie sicher abgelegt hast, zum Beispiel in deinem Passwortmanager.
- Die Seite zeigt, wie viele unbenutzte Codes noch übrig sind.
- **Neu erzeugen** (**Codes erstellen**) macht einen neuen Satz. Die alten Codes funktionieren dann nicht mehr.

Wähle im Schritt „Bestätige, dass du es bist“ **Wiederherstellungscode verwenden** und tippe einen ein.

### Verknüpfte Konten

Hat dein Admin Single Sign-on eingerichtet, kannst du dein Konto mit **… -Konto verknüpfen** verbinden und dich danach mit diesem Anbieter anmelden. Du wirst dafür zum Anbieter weitergeleitet. **Trennen** hebt die Verknüpfung auf.

## Geräte

### Angemeldete Geräte

Die Liste zeigt jedes Gerät, auf dem du angemeldet bist, mit der letzten Aktivität. Dein eigenes ist als **Dieses Gerät** markiert.

- **Abmelden** beendet die Sitzung eines Geräts.
- **Alle anderen Geräte abmelden** beendet alle anderen Sitzungen auf einmal.
- Kennst du ein Gerät nicht, melde es ab und ändere dein Passwort.

### Lese-Apps und E-Reader

Hier legst du für jeden Kobo und jede Lese-App ein eigenes Passwort an und widerrufst es, wenn das Gerät weg ist. Siehe [E-Reader und Lese-Apps](e-readers.md).

## Weiter

Weiter mit [E-Reader und Lese-Apps](e-readers.md). Wie die Anmeldung im Hintergrund funktioniert, steht unter [Authentication](../../authentication.md) (auf Englisch).
