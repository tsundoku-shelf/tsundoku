# Requests

Fehlt etwas im Regal? Such es und frag es an. Tsundoku sucht danach, lädt es herunter und legt es in die passende Bibliothek. Du musst nicht wissen, woher es kommt.

Requests funktionieren nur, wenn dein Admin die Download-Seite von Tsundoku eingerichtet hat. Wenn nicht, sagt dir ein Hinweis das (zum Beispiel „Prowlarr ist nicht eingerichtet“). Frag dann deinen Admin.

## Ein Buch anfragen

1. Öffne **Requests** in der Navigation (auf dem Handy in der unteren Leiste).
2. Gib im Suchfeld **Titel, Autor oder ISBN** ein.
3. Wähle bei Bedarf einen **Typ**: **Alle**, **Bücher**, **Manga** oder **Comics**.
4. Wähle **Suchen**. Die Treffer stammen aus den Metadaten-Quellen, die dein Admin eingeschaltet hat, und sind nach **Autoren**, **Serien**, **Bücher**, **Manga** und **Comics** gruppiert. Mit **Anzeigen** grenzt du sie ein, oder du wählst einen Autor, um nur seine Werke zu sehen.
5. Wähle **Anfragen** beim gewünschten Treffer.

Ein Treffer, der schon in einer Bibliothek steht, die du sehen darfst, zeigt **Schon im Regal**. Einer, den schon jemand angefragt hat, zeigt **Angefragt**, damit nichts doppelt angefragt wird.

Steht dort „Für diesen Typ ist keine Metadaten-Quelle aktiv“, muss ein Admin zuerst welche einschalten.

## Eine ganze Serie anlegen

Eine Serie, die du noch nicht hast, legst du direkt aus der Suche an.

1. Suche nach ihrem Namen. Serien erkennst du am Knopf **Bände wählen** statt **Anfragen**: Manga und Comics stehen in ihren eigenen Gruppen, Buchreihen unter **Serien**.
2. Wähle **Bände wählen**. Tsundoku zeigt die bekannten Bände mit Titel und Erscheinungsdatum. Schon erschienene Bände sind ausgewählt; bei Serien mit mehr als 50 Bänden wählst du selbst. Sonderbände stehen in einer eigenen Liste und sind nie vorausgewählt.
3. Nimm die Bände heraus, die du nicht möchtest. Auf einmal gehen bis zu 200, den Rest fragst du später auf der Serienseite an. Kennt keine Quelle die Bände, trägst du ein, wie viele es gibt.
4. Wähle **Bibliothek** und **Sprache**. Bibliothekare und Admins können außerdem **Neue Bände automatisch laden** einschalten.
5. Wähle **Serie anlegen und … Bände anfragen**.

Die Serie steht sofort im Regal, zunächst leer, und füllt sich mit den eintreffenden Bänden. Brauchen deine Requests eine Freigabe, sehen andere die Serie erst, wenn der erste Band freigegeben ist. Werden alle Requests einer solchen Serie abgelehnt oder abgebrochen, verschwindet sie wieder. Bibliothekare und Admins können eine Serie auch anlegen, ohne etwas anzufragen, und eine Serie ohne Bücher im Menü mit **Serie entfernen** wieder aus dem Regal nehmen.

Buchreihen erscheinen nur, wenn eine Quelle eingeschaltet ist, die Reihen kennt, zum Beispiel Goodreads, Hardcover, buecherserien.de oder Wikipedia. Findest du keine, frag deinen Admin.

### Eine Serienkarte bei den Büchern

Manchmal wird eine Reihe nur als einzelne Bücher gefunden. Sie stehen dann unter **Serien** in einer Karte wie „Serie: Dune“; öffne sie, um die Bände zu sehen. **… Bände anfragen** auf der Karte fragt sie alle mit einem Klick an, nacheinander und ohne die Karte zu öffnen. Bände, die schon angefragt sind oder im Regal stehen, werden ausgelassen. Erfasst sind nur die Bände, die die Suche gefunden hat, also nicht unbedingt die ganze Reihe. Geht etwas schief, zählt der Knopf die übrigen Bände, und du kannst ihn erneut wählen.

### Gesamtausgaben und Sammelbände

Tsundoku bevorzugt einzelne Bände. Gesamtausgaben, Schuber und Sammelbände stehen eingeklappt unter **Gesamtausgaben und Sammelbände** am Ende der Treffer. Für einen einzelnen Band werden sie nicht automatisch geladen. Ein Download, der mehrere Einzelbände enthält, wird nur genommen, wenn es den Band nicht allein gibt.

## Deine Requests verfolgen

Unter der Suche stehen deine Requests in Reitern:

| Reiter | Zeigt |
| --- | --- |
| **Offen** | Requests, die noch unterwegs sind |
| **Erledigt** | Requests, die abgeschlossen sind: im Regal, abgelehnt oder abgebrochen |
| **Fehler** | Requests, bei denen nichts geladen oder importiert werden konnte |

Jeder Request ist eine Karte mit Cover, Titel, Typ, Autor, Band und dem Zeitpunkt deiner Anfrage. Eine Statuszeile sagt dir, wo er steht.

| Status | Bedeutung |
| --- | --- |
| **Freigabe nötig** | Ein Bibliothekar oder Admin muss ihn erst freigeben. |
| **Freigegeben** | Freigegeben, wartet auf die Suche. |
| **Sucht** | Tsundoku sucht ein passendes Release. Passt noch nichts, sucht es weiter. Ein Request für einen Band nimmt nur Releases mit genau dieser Nummer. |
| **Lädt** | Der Download läuft. Du siehst Fortschritt und Restzeit. |
| **Import läuft…** | Der Download ist fertig und wird in die Bibliothek einsortiert. |
| **Im Regal** | Erledigt. Das Buch ist in deiner Bibliothek. |
| **Fehlgeschlagen** | Es ließ sich nichts laden. Die Karte nennt den Grund. |
| **Abgelehnt** | Ein Bibliothekar oder Admin hat abgelehnt. Die Karte kann seinen Grund zeigen. |
| **Abgebrochen** | Der Request wurde zurückgezogen. |

## Was nach der Anfrage passiert

1. **Freigabe.** Dein Request wartet zuerst darauf, dass ein Bibliothekar oder Admin ihn freigibt. Hat dein Admin deinem Konto die automatische Freigabe gegeben, entfällt dieser Schritt.
2. **Suchen und Laden.** Tsundoku sucht ein passendes Release, übergibt es an einen Download-Client und verfolgt den Fortschritt.
3. **Import.** Der fertige Download wird wie der Rest der Bibliothek benannt und einsortiert und in die passende Bibliothek gelegt. Der Request wechselt auf **Im Regal**.
4. **Lesen.** Wähle auf der fertigen Karte **Lesen**, um es zu öffnen, oder **In der Bibliothek**, wenn die Karte nicht direkt auf das Buch verlinken kann.

## Abbrechen, wiederholen, aufräumen

- Solange ein Request noch unterwegs ist, kannst du ihn mit **Abbrechen** zurückziehen. Läuft schon der Download oder der Import, fragt Tsundoku vorher nach: Der Download wird gestoppt und entfernt, unvollständig geladene Daten werden gelöscht, und das Buch kommt nicht in die Bibliothek.
- Einen abgelehnten, abgebrochenen oder fehlgeschlagenen Request kannst du mit **Erneut anfragen** noch einmal stellen.
- **Details** zeigt mehr über einen Request, etwa wer ihn wann gestellt hat.
- Erledigte Requests nimmst du mit **Aus der Liste entfernen** von der Liste, oder alle auf einmal mit **Erledigte entfernen** im Reiter **Erledigt**. Die Bücher bleiben in der Bibliothek.

Du siehst nur deine eigenen Requests. Bibliothekare und Admins sehen die aller Benutzer und entscheiden über Freigaben.

## Fehlende Bände einer Serie

Auf einer Serienseite zeigt der Kopf, wie viele Bände du hast, zum Beispiel „6 von 10 im Regal“. Gibt es Lücken:

- **Fehlende anfragen (n)** fragt alle fehlenden Bände auf einmal an.
- Eine Lücke in der Bandliste ist mit **Fehlt** markiert und hat einen Knopf **Anfragen** für genau diesen Band.
- Bände, die erst erscheinen, zeigen **Kommt** mit dem Datum.
- Als Autor trägt der Request den Autor des Bandes, sobald die Metadaten ihn kennen. Der Serienautor ist nur der Ersatz, denn nicht jeder Band stammt vom Autor der Serie.

Danach gehen die Bände denselben Weg wie jeder andere Request. Die Meldung „2 Bände angefragt; sie warten auf Freigabe.“ sagt dir, wenn noch eine Freigabe nötig ist.

### Alle fehlenden Bände auf einmal

Für Bibliothekare und Admins: Stelle in der **Bibliothek** (oder in einer einzelnen Bibliothek) den Schalter **Ansicht** auf **Lücken**. Die Seite hat bis zu drei Abschnitte. Der kleine Streifen in jeder Zeile steht für die Bände: im Regal, fehlt oder angefragt. Der Schalter **Medientyp** gilt auch hier.

- **Fehlt:** Serien mit Bänden, die weder im Regal noch angefragt sind, zum Beispiel „Fehlt 3, 5–7“. Sortiere sie nach **Titel**, **Die meisten fehlen** oder **Fast vollständig**.
- **Alles angefragt:** Serien, bei denen alles Fehlende angefragt, aber noch nicht im Regal ist.
- **Bandzahl unbekannt:** Serien, bei denen noch nicht bekannt ist, wie viele Bände es gibt. Darum lässt sich nicht sagen, ob etwas fehlt. Ein gestricheltes Feld und „Nr. 4 übersprungen?“ weisen auf eine Nummer hin, die nicht in deinem Regal steht, obwohl spätere da sind.

In den ersten beiden Abschnitten:

- **Anfragen** (oder **2 anfragen**) fragt alle fehlenden Bände dieser Serie an. Der Pfeil öffnet die Bandliste: Dort fragst du Bände einzeln an oder siehst, wie weit ein Request ist.
- Es gelten dieselben Regeln wie auf der Serienseite: Sonderbände, angekündigte Bände und als vollständig markierte Serien stehen nicht dabei.

Bei Serien mit unbekannter Bandzahl:

- **Bandzahlen suchen** fragt für alle bei deinen Anbietern nach. Das kann dauern; die Seite aktualisiert sich ein paar Minuten lang selbst.
- Mit **Anzahl eintragen** tippst du ein, wie viele Bände die Reihe insgesamt hat. Danach rückt die Serie nach oben zu **Fehlt** oder verschwindet, wenn du alle hast.
- Das Menü **⋯** sucht nur für diese Serie, öffnet ihre Bandliste zum Pflegen oder markiert die Reihe als vollständig (direkt danach mit **Rückgängig**).

## Weiter

Weiter mit [Dein Konto](account.md). Die technischen Einzelheiten stehen in der [Requests-Referenz](../../requests.md) (auf Englisch).
