# Bibliothek

In der **Bibliothek** stehen deine Bücher, Manga und Comics. Diese Seite erklärt, wie sie aufgebaut ist und wie du findest, was du lesen möchtest.

## Bibliotheken, Serien und Bände

- Eine **Bibliothek** ist eine Sammlung, die ein Admin eingerichtet hat, zum Beispiel „Romane“ oder „Manga“. Jede Bibliothek enthält eine Art von Medien: **Bücher**, **Manga** oder **Comics**. Die Art bestimmt, welcher Reader eine Datei öffnet und welche [Leser-Einstellungen](reader-settings.md) gelten.
- Eine **Serie** fasst die **Bände** zusammen, die zusammengehören (bei einem Manga etwa Band 1 bis 20). Ein **einzelner Band** ist ein Buch ohne Serie.
- Du siehst nur die Bibliotheken, die dein Admin für dich freigegeben hat.

## Das Regal

Wähle **Bibliothek**, um alle deine Bibliotheken als Regale zu sehen, eine Reihe pro Bibliothek. Die Überschrift zeigt den Namen der Bibliothek mit der Zahl der Serien und Bände. Wähle sie, um die Bibliothek zu öffnen.

![Das Regal](../../screenshots/shelf-paper.png)

- Serien stehen als Bündel von Buchrücken im Regal, einzelne Bände stehen mit dem Cover nach vorn. Ein kleines Etikett unter einem Eintrag zeigt, ob er neu, angefangen oder gelesen ist.
- Hast du Bibliotheken mehrerer Arten, grenzt der Schalter **Medientyp** (**Alle**, **Bücher**, **Manga**, **Comics**) die Regale ein.
- In einer Bibliothek wechselt der Schalter **Ansicht** zwischen **Regal** und **Autoren** (wenn die Bibliothek Autoren hat).
- Die Ansicht **Autoren** listet die Autoren mit einem Buchstabenregister (**Zu einem Buchstaben springen**). Wähle einen Autor für eine Seite mit Porträt, Biografie und allen seinen Werken in deinen Bibliotheken.

## Sortieren

Neben dem Suchfeld sortieren eine Auswahl und ein Knopf die Regale. Der Knopf kehrt die Richtung um.

| Sortierung | Ordnet nach |
| --- | --- |
| **Titel** | Dem Titel, führende Artikel werden ignoriert |
| **Autor** | Dem Autor |
| **Zuletzt hinzugefügt** | Wann es ins Regal kam, das Neueste zuerst |
| **Zuletzt gelesen** | Wann du es zuletzt gelesen hast, das Jüngste zuerst |
| **Erscheinungsjahr** | Dem Erscheinungsjahr, das Neueste zuerst |

Einträge ohne Wert (ohne Autor, nie gelesen, ohne Jahr) stehen immer am Ende. Deine Wahl wird pro Bibliothek gespeichert und folgt dir auf deine anderen Geräte. Während eine Suche läuft, ist die Sortierung ausgeblendet, denn Treffer haben ihre eigene Reihenfolge. Mehr dazu steht in [Library shelves](../../library.md) (auf Englisch).

## Eine Serie

Wähle eine Serie, um ihre Seite zu öffnen.

- Der Kopf zeigt Cover, Titel, Autoren und wie viele Bände du gelesen hast, dazu einen Hauptknopf: **Mit dem Lesen beginnen**, **Weiterlesen** oder **Nochmal lesen**.
- Darunter stehen die Bände auf Regalbrettern mit ihrer Bandnummer. Ein Fortschrittsbalken markiert den Band, den du gerade liest, ein Haken die gelesenen. **Ansicht** wechselt zwischen **Regal** und **Liste**.
- Lange Serien sind in Bereiche wie „Bände 1–20“ unterteilt; **Weitere Bände** zeigt den Rest.
- Das Menü „⋯“ enthält **Alle als gelesen markieren** und **Alle als ungelesen markieren**. Letzteres fragt vorher nach, denn es verwirft den Lesefortschritt aller Bände.
- Hat die Serie Lücken, zeigt der Kopf, wie viele Bände du hast, und ein Knopf fragt die fehlenden an. Siehe [Requests](requests.md).

![Eine Serienseite](../../screenshots/series-paper.png)

### Bände pflegen

Bibliothekare und Admins pflegen die Bandliste einer Serie von Hand: **⋯ > Bände pflegen**. Das Fenster listet jeden Band mit Nummer, Titel, Autor, Erscheinungsdatum und Status; oben steht die Bandanzahl der Serie.

- Eigene Eingaben sind als **Von Hand** markiert. Sie haben Vorrang vor den Angaben der Anbieter und bleiben bei jedem Metadaten-Lauf und jedem Neu-Scan erhalten. Der Pfeil neben einem Wert holt den Anbieterwert zurück.
- Bände, die im Regal stehen, werden im Buch selbst geändert, genau wie im Metadaten-Editor: Die geänderten Felder werden manuell und gesperrt, verwaltete Bibliotheken schreiben sie in die Datei.
- **Band hinzufügen** und **Bände bis Nr. n** legen Bände an, die kein Anbieter kennt, etwa angekündigte. Sie zählen als bekannte Bände, auch über die Bandanzahl hinaus.
- Ein falscher Anbieter-Band (etwa ein Schuber) lässt sich über sein Menü ausblenden. Er ist dann keine Lücke und wird nicht aufgelistet; **Ausgeblendet** unten zeigt ihn wieder.

## Ein Band

Wähle einen Band, um seine Angaben zu sehen: Cover, Beschreibung, Genres und eine Reihe von Angaben wie Autoren, Verlag, Erscheinungsdatum, Seitenzahl, Format, Dateigröße, ISBN, Sprache und Altersfreigabe.

- Der Hauptknopf heißt je nach Fortschritt **Lesen**, **Weiterlesen** oder **Nochmal lesen**. Eine Zeile zeigt, wie viel du gelesen hast („42 % gelesen“), oder **Ungelesen** beziehungsweise **Gelesen**.
- **Als gelesen markieren** und **Als ungelesen markieren** setzen den Zustand von Hand. Gelesen heißt 99,9 % oder mehr; ein Buch als ungelesen zu markieren verwirft seinen Fortschritt.
- Die Pfeile zum vorherigen und nächsten Band springen durch die Serie.
- **Offline speichern** legt den Band auf dein Gerät. Siehe [Offline lesen](offline.md).

![Ein Band](../../screenshots/book-paper.png)

## Suche

Tippe in das Suchfeld auf der Bibliotheksseite oder innerhalb einer Bibliothek. Die Treffer erscheinen schon beim Tippen, getrennt in **Serien** und **Bände**.

- Auf der Seite Bibliothek durchsucht die Suche alle Bibliotheken, die du sehen darfst, und folgt dem Schalter für den Medientyp. In einer Bibliothek durchsucht sie nur diese.
- Drücke `/` irgendwo, um ins Feld zu springen, und `Esc`, um es zu leeren.
- Serien findet die Suche über Titel, Originaltitel und alternative Titel, Autoren, Genres, Schlagwörter und Verlag. Bände über Titel, Autoren, den Titel ihrer Serie, ISBN und Verlag.
- Jedes Wort muss passen, jeweils als Wortanfang: „dra rid“ findet „Dragon Rider“. Groß- und Kleinschreibung sowie Akzente spielen keine Rolle. Eine Zahl mit zehn oder mehr Ziffern wird als ISBN behandelt.
- Der Suchtext bleibt in der Adresse, mit „Zurück“ kommst du also zu deinen Treffern.

Die Suche betrachtet die Metadaten deiner Bibliothek, nicht den Text in den Büchern. Um in einem Buch zu suchen, nutze die Suche im [Reader](reading.md#inhalt-und-suche). Technische Details stehen in [Library search](../../search.md) (auf Englisch).

## Weiter

Weiter mit [Lesen](reading.md).
