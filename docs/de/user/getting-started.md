# Erste Schritte

Diese Seite behandelt die Anmeldung, die Startseite, die Orientierung in der App und die beiden Dinge, die du zuerst anpassen kannst: Sprache und Aussehen.

## Anmelden

Öffne die Adresse deines Tsundoku-Servers, zum Beispiel `https://books.example.com`. Die Anmeldeseite bietet die Wege an, die dein Admin eingeschaltet hat.

1. Gib deinen **Benutzernamen** und dein **Passwort** ein.
2. Setze den Haken bei **Auf diesem Gerät angemeldet bleiben**, wenn es dein eigenes Gerät ist.
3. Wähle **Anmelden**.

Weitere Wege zur Anmeldung:

- **Mit Passkey anmelden**: Du nutzt Fingerabdruck, Gesicht oder Geräte-PIN statt eines Passworts. Den Passkey richtest du vorher unter [Dein Konto](account.md#passkeys) ein.
- **Mit … anmelden**: Hat dein Admin einen Single-Sign-on-Anbieter verbunden, erscheint dessen Knopf unter „oder“. Er trägt den Namen des Anbieters.
- **Zweiter Schritt**: Hast du die Anmeldung in zwei Schritten eingeschaltet, fragt Tsundoku nach dem Passwort „Bestätige, dass du es bist“. Nimm den Code aus deiner Authenticator-App, deinen Passkey oder einen Wiederherstellungscode (**Wiederherstellungscode verwenden**).

Hast du noch kein Konto, frag den Admin deines Servers.

## Die Startseite

Nach der Anmeldung landest du auf **Start**. Die Seite begrüßt dich und zeigt, wie viele Bände in deinem Regal stehen. Darunter stehen diese Bereiche. Ein Bereich, der nichts zu zeigen hat, bleibt weg.

- **Weiterlesen**: die Bücher, die du angefangen hast, mit Cover, Titel und Fortschrittsbalken. Wähle eins, um dort weiterzumachen. Der Knopf **Details** (ein i im Kreis) rechts öffnet stattdessen die Details zum Buch.
- **Als Nächstes**: der nächste Band der Serien, deren letzten Band du beendet hast. Die Karten funktionieren wie bei **Weiterlesen**.
- **Neu im Regal**: die neuesten Zugänge, mit dem Link **Zur Bibliothek**. Ein Cover öffnet die Details zum Buch.
- **Mehr von** einem Autor: weitere Bücher eines Autors. Ein Cover öffnet die Details zum Buch, **Zum Autor** öffnet die Seite des Autors.
- **Fast geschafft**: Serien, denen nur wenige Bände fehlen. Du siehst, wie viele du hast und welche fehlen. Eine Karte öffnet die Serie. Diesen Bereich sehen nur Bibliothekare und Admins.
- **Vom Stapel gezogen**: ein Buch aus deinem Regal, das noch wartet. **Anderen ziehen** wählt ein anderes. Das Buch selbst zeigt seine Details oder seine Serie. Der Lese-Knopf öffnet den Reader.
- **Unterwegs**: bis zu vier Requests, die gerade gesucht, geladen oder importiert werden, mit einem Link zu allen Requests.
- **Erscheint bald**: angekündigte Bände deiner Serien mit ihrem Erscheinungsdatum.
- **Neu in deinen Serien**: Bände, die später zu einer Serie dazugekommen sind. Ein Band zeigt seine Details, und ein Knopf öffnet ihn gleich zum Lesen.
- **Dein Lesejahr**: die Bände, die du dieses Jahr beendet hast, deine Lesetage und ein Balken pro Monat. Es zählen Bände, die du im Reader oder auf einem Kobo beendet hast. Eine ganze Serie als gelesen zu markieren zählt nicht.

Jedes Buch auf der Startseite hat ein Etikett mit einem Ring und dem Wort **Gelesen** oder **Ungelesen**. Unter einem Cover im Regal steht darauf wie in der Bibliothek der Band oder der Autor; unter **Mehr von** einem Autor steht statt des Autors das Dateiformat. Mit einem Tipp darauf markierst du das Buch als gelesen oder ungelesen. Das Buch bleibt an seinem Platz, bis du **Start** wieder öffnest, und die Meldung, die erscheint, bietet **Rückgängig** an. Mehr dazu unter [Als gelesen markieren](library.md#als-gelesen-markieren).

Was du sehen willst, legst du über **Anpassen** unter der Begrüßung fest. Schalte Bereiche ein oder aus. Die Auswahl wird sofort in deinem Konto gespeichert.

Steht dort „Für dich wurden noch keine Bibliotheken freigegeben“, bitte einen Admin um Zugriff.

## Orientierung

Am Computer hat die Kopfzeile **Start**, **Bibliothek** und **Requests**, dazu ein Suchfeld auf den Bibliotheksseiten und den Konto-Knopf.

Auf dem Handy liegen dieselben drei Bereiche in einer Leiste am unteren Rand, damit alles in Daumenreichweite ist. In einer Serie zeigt die Kopfzeile einen Zurück-Knopf. Tippst du in einer geöffneten Serie noch einmal auf **Bibliothek**, kommst du zu den Regalen zurück. Mehr zu den Regalen steht unter [Bibliothek](library.md).

![Das Layout auf dem Handy](../../screenshots/phone-paper.png)

Der Konto-Knopf (dein Avatar) öffnet ein Menü:

| Eintrag | Wofür |
| --- | --- |
| **Mein Konto** | Profil, Passwort, Sicherheit und Geräte. Siehe [Dein Konto](account.md). |
| **Auf diesem Gerät** | Die Bücher, die du offline gespeichert hast. Siehe [Offline lesen](offline.md). |
| **App installieren** | Legt Tsundoku auf deinen Home-Bildschirm. Nur sichtbar, solange die App nicht installiert ist. |
| **Darstellung** | Das Theme (Papier oder Tusche) und bei Tusche die Farben. |
| **Hell oder dunkel** | **Hell**, **Dunkel** oder **System**. |
| **Abmelden** | Beendet die Sitzung auf diesem Gerät. |

Admins und Bibliothekare sehen weitere Einträge für die Verwaltung.

## Theme und Farbmodus

Zwei Einstellungen bestimmen das Aussehen. Du findest sie unter **Mein Konto** im Bereich Profil und im Kontomenü:

- **Darstellung**: **Papier** (hell, Serifenschrift in den Überschriften, Holzregal) oder **Tusche** (Schwarz-Weiß mit orangefarbener Signalfarbe, wie im Comicladen).
- **Farben** (nur bei Tusche): **Schwarz-Weiß** (die Voreinstellung), **Farbtupfer** (dasselbe Schwarz-Weiß, aber Buchrücken, Serienbilder und Autorenporträts sind farbig) oder **Holzschnitt** (Linien in Indigo statt Schwarz, warmes Papier, ein Regalbrett aus Holz und gedeckte Farben). Du kannst sie auch im Avatar-Menü wählen.
- **Hell oder dunkel**: **Hell**, **Dunkel** oder **System**. „System“ folgt der Einstellung deines Geräts.

Beides ist unabhängig voneinander: Du kannst Tusche mit hellem Modus oder Papier mit dunklem Modus kombinieren. Die Wahl wird in deinem Konto gespeichert und gilt auf allen deinen Geräten.

![Das Regal im Theme Tusche, dunkler Modus](../../screenshots/shelf-ink-dark.png)

Der Reader hat eigene Papier- und Hintergrundfarben. Siehe [Leser-Einstellungen](reader-settings.md).

## Sprache

Die App gibt es auf Deutsch und Englisch. Unter **Mein Konto** findest du die Einstellung **Sprache** mit **Automatisch (Browser)**, **English** und **Deutsch**. Auch auf der Anmeldeseite gibt es eine kleine Sprachauswahl. „Automatisch“ folgt deinem Browser.

## Weiter

Weiter mit [Bibliothek](library.md).
