# Android-App

Die Tsundoku-App für Android zeigt deinen Server in ihrer eigenen Webansicht, im Vollbild. Chrome brauchst du nicht. Alles funktioniert wie im Browser: die Anmeldung, der Reader, Bücher offline speichern und dein Fortschritt. Neuerungen der Web-App kommen sofort bei dir an, weil die App die Seite von deinem Server zeigt.

Eine App passt zu jedem Tsundoku-Server. Beim ersten Start gibst du die Adresse deines Servers ein.

## App herunterladen

- **Google Play:** kommt bald. Der Link erscheint hier, sobald die App gelistet ist.
- **APK:** An jedem Release der App auf [GitHub](https://github.com/tsundoku-shelf/tsundoku-android/releases) hängt die App als APK-Datei. Lade sie auf dein Handy und öffne sie. Android fragt einmal, ob du die Installation aus deinem Browser oder Dateimanager erlauben willst.

Wenn du Tsundoku im Browser auf einem Android-Handy öffnest, bietet dir die Seite die App selbst an: Die Karte auf der Startseite und **Android-App** im Konto-Menü öffnen eine kurze Anleitung. Lade die APK von GitHub herunter, öffne sie zum Installieren und tippe dann auf **In der App öffnen**. Die App öffnet sich mit der Adresse dieses Servers schon ausgefüllt, und du bestätigst nur.

Die App nutzt **Android System WebView**, das zu Android gehört. Es muss Version 111 oder neuer sein; aktualisiert wird es über den Play Store.

## Ältere Geräte (Android 5 bis 7)

Für ältere Geräte, zum Beispiel das Fire HD 10 von 2017, gibt es eine eigene App: Lade `tsundoku_legacy_android.apk` aus dem [neuesten Release](https://github.com/tsundoku-shelf/tsundoku-android/releases/latest) herunter und öffne die Datei zum Installieren.

Tsundoku bietet dir auf diesen Geräten selbst die passende App an: Im Browser verlinkt die Anleitung hinter **Android-App** diesen Download und zeigt die Serveradresse zum Eintippen. Ein sehr alter Browser, in dem Tsundoku gar nicht läuft, zeigt statt einer leeren Seite einen Hinweis mit dem Download.

- Sie bringt ihre eigene Browser-Engine mit, statt Android System WebView zu nutzen, deshalb ist der Download größer.
- Sie wird neben der normalen App installiert.
- Ihre Engine bekommt keine Sicherheitsupdates mehr. Nutze sie nur für deinen eigenen Server.
- Ab Android 8 nimmst du die normale App.
- Passkeys stehen möglicherweise nicht zur Verfügung. Melde dich dann mit deinem Passwort an.

## Erster Start

1. Öffne die App.
2. Gib die Adresse deines Servers ein, zum Beispiel `https://books.example.com`. Frag deinen Admin, wenn du sie nicht kennst.
3. Tsundoku öffnet sich, und du meldest dich wie gewohnt an.

Die Adresse muss mit `https://` beginnen.

Die Systemleisten (Status- und Navigationsleiste) folgen deinem Tsundoku-Theme und dem hellen oder dunklen Modus. Sie ändern sich sofort, ohne Neuladen.

## Umstieg von App 1.x

Die App 1.x hat Tsundoku in Chrome angezeigt. Ab Version 2.0 hat die App ihre eigenen Daten. Nach dem Update musst du deshalb:

- dich einmal neu anmelden;
- deine Offline-Bücher erneut speichern.

## Anmelden

- **Passwort:** funktioniert wie im Browser.
- **Passkey:** funktioniert in der App, wenn dein Server aktuell und dafür eingerichtet ist (siehe [Android-App (Admin)](../admin/android-app.md)). Ist er das nicht, melde dich mit deinem Passwort an.
- **Single Sign-on:** Die Seite des Anbieters öffnet sich in der App. Manche Anbieter lehnen die Anmeldung innerhalb einer App ab (Google tut das). Melde dich dann mit deinem Passwort oder einem Passkey an.

## Downloads

Dateien, die du in der App herunterlädst, zum Beispiel deine Wiederherstellungscodes, landen im Ordner **Downloads** deines Handys.

## Server wechseln

Öffne in Tsundoku **Konto** und dann **Android-App** und tippe auf **Server wechseln**. Auf der Anmeldeseite tippst du stattdessen auf **Anderen Server verwenden**, zum Beispiel wenn die Adresse falsch war. Die App wechselt kurz zu ihrem eigenen Bildschirm, wo du die neue Adresse eingibst.

Du kannst auch das App-Symbol auf dem Startbildschirm gedrückt halten und **Server wechseln** wählen.

## Nach Updates suchen

Öffne **Konto**, dann **Android-App**, und tippe auf **Nach Updates suchen**. In der Google-Play-Version öffnet das die Seite der App im Play Store. Du kannst auch das App-Symbol gedrückt halten und **Nach Updates suchen** wählen.

## Offline lesen

Bücher, die du offline speicherst, liegen in der App selbst, nicht in Chrome. Löschst du die Daten der App oder deinstallierst sie, sind auch die gespeicherten Bücher weg. Mehr dazu unter [Offline lesen](offline.md).
