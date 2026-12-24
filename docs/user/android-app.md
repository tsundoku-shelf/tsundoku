# Android app

The Tsundoku app for Android shows your server in its own web view, fullscreen. You do not need Chrome. Everything works as in the browser: sign-in, the reader, saving books for offline reading and your progress. Updates to the web app reach you at once, because the app shows the page from your server.

One app works for every Tsundoku server. On the first start you enter the address of yours.

## Get the app

- **Google Play:** coming soon. The link will appear here once the app is listed.
- **APK:** every release of the app on [GitHub](https://github.com/tsundoku-shelf/tsundoku-android/releases) has the app attached as an APK file. Download it on your phone and open it. Android asks once to allow installing from your browser or file manager.

If you open Tsundoku in a browser on an Android phone, the site offers the app itself: the card on the home page and **Android app** in the account menu open a short guide. Download the APK from GitHub, open it to install, then tap **Open in app**. The app opens with the address of this server already filled in, and you only confirm.

The app uses **Android System WebView**, which is part of Android. It must be version 111 or newer; it is updated through the Play Store.

## Older devices (Android 5 to 7)

For older devices, for example the Fire HD 10 of 2017, there is a separate app: download `tsundoku_legacy_android.apk` from the [latest release](https://github.com/tsundoku-shelf/tsundoku-android/releases/latest) and open it to install.

Tsundoku offers the right app itself on these devices: in the browser, the guide behind **Android app** links this download and shows the server address to type in. A very old browser that cannot run Tsundoku at all shows a notice with the download instead of a blank page.

- It brings its own browser engine instead of using Android System WebView, so the download is larger.
- It installs beside the normal app.
- Its engine gets no more security updates. Use it only for your own server.
- On Android 8 and newer, use the normal app.
- Passkeys may not be available. Sign in with your password then.

## First start

1. Open the app.
2. Enter the address of your server, for example `https://books.example.com`. Ask your admin if you do not know it.
3. Tsundoku opens and you sign in as usual.

The address must start with `https://`.

The system bars (status and navigation bar) follow your Tsundoku theme and light or dark mode. They change at once, without a reload.

## Updating from app 1.x

App 1.x showed Tsundoku in Chrome. From version 2.0 the app keeps its own data, so after the update you:

- sign in again, once;
- save your offline books again.

## Signing in

- **Password:** works as in the browser.
- **Passkey:** works in the app if your server is up to date and set up for it (see [Android app (admin)](../admin/android-app.md)). If it is not, sign in with your password.
- **Single sign-on:** the provider's page opens inside the app. Some providers refuse to sign in inside an app (Google does). Sign in with your password or a passkey then.

## Downloads

Files you download in the app, such as your recovery codes, go to the **Downloads** folder of your phone.

## Change the server

Open **Account** and then **Android app** in Tsundoku and tap **Change server**. On the sign-in page, tap **Use a different server** instead, for example when the address was wrong. The app switches briefly to its own screen where you enter the new address.

You can also long-press the app icon on the home screen and choose **Change server**.

## Check for updates

Open **Account**, then **Android app**, and tap **Check for updates**. In the Google Play version this opens the app's page in the Play Store. You can also long-press the app icon and choose **Check for updates**.

## Offline reading

Books you save for offline reading are kept in the app itself, not in Chrome. If you clear the app's data or uninstall the app, the saved books are gone as well. More in [Offline reading](offline.md).
