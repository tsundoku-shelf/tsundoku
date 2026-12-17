# Android-App

Die Tsundoku-App für Android ist eine schlanke Hülle um die Web-App. Sie öffnet deinen Server in Chrome, im Vollbild und ohne Adressleiste. Alles funktioniert genau wie im Browser: Anmeldung mit Passkeys, der Reader, Bücher offline speichern und dein Fortschritt. Neuerungen der Web-App kommen sofort bei dir an, weil die App die Seite von deinem Server zeigt.

Eine App passt zu jedem Tsundoku-Server. Beim ersten Start gibst du die Adresse deines Servers ein.

## App herunterladen

- **Google Play:** kommt bald. Der Link erscheint hier, sobald die App gelistet ist.
- **APK:** An jedem Release der App auf [GitHub](https://github.com/tsundoku-shelf/tsundoku-android/releases) hängt die App als APK-Datei. Lade sie auf dein Handy und öffne sie. Android fragt einmal, ob du die Installation aus deinem Browser oder Dateimanager erlauben willst.

Wenn du Tsundoku im Browser auf einem Android-Handy öffnest, bietet dir die Seite die App selbst an: Die Karte auf der Startseite und **Android-App** im Konto-Menü öffnen eine kurze Anleitung. Lade die APK von GitHub herunter, öffne sie zum Installieren und tippe dann auf **In der App öffnen**. Die App öffnet sich mit der Adresse dieses Servers schon ausgefüllt, und du bestätigst nur.

Die App braucht Chrome oder einen anderen Browser, der Trusted Web Activities unterstützt. Chrome ist auf den meisten Android-Handys installiert.

## Erster Start

1. Öffne die App.
2. Gib die Adresse deines Servers ein, zum Beispiel `https://books.example.com`. Frag deinen Admin, wenn du sie nicht kennst.
3. Tsundoku öffnet sich, und du meldest dich wie gewohnt an.

Die Adresse muss mit `https://` beginnen.

Die Systemleisten (Status- und Navigationsleiste) folgen deinem Tsundoku-Theme und dem hellen oder dunklen Modus. Nachdem du Theme oder Modus geändert hast, lädt die Ansicht kurz neu, damit die Leisten die neuen Farben übernehmen.

## Server wechseln

Öffne in Tsundoku **Konto** und dann **Android-App** und tippe auf **Server wechseln**. Auf der Anmeldeseite tippst du stattdessen auf **Anderen Server verwenden**, zum Beispiel wenn die Adresse falsch war. Die App wechselt kurz zu ihrem eigenen Bildschirm, wo du die neue Adresse eingibst.

Du kannst auch das App-Symbol auf dem Startbildschirm gedrückt halten und **Server wechseln** wählen.

## Nach Updates suchen

Öffne **Konto**, dann **Android-App**, und tippe auf **Nach Updates suchen**. In der Google-Play-Version öffnet das die Seite der App im Play Store. Du kannst auch das App-Symbol gedrückt halten und **Nach Updates suchen** wählen.

## Wenn oben die Adressleiste erscheint

Dann konnte Chrome nicht prüfen, dass die App zu deinem Server gehört, und zeigt die Seite wie eine normale Website. Passkeys und Offline-Lesen funktionieren trotzdem, aber die App ist nicht im Vollbild. Auf dem Server fehlt ein kleiner Einrichtungsschritt: Frag deinen Admin, der ihn unter [Android-App (Admin)](../admin/android-app.md) findet.

## Offline lesen

Bücher, die du offline speicherst, liegen in den Browserdaten von Chrome, genau wie bei der installierten Web-App. Sie liegen nicht in der App selbst. Löschst du in Chrome die Websitedaten deines Servers, sind auch die gespeicherten Bücher weg. Mehr dazu unter [Offline lesen](offline.md).
