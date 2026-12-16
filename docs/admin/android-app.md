# Android app

Tsundoku has an official Android app. It is a Trusted Web Activity: it opens your server in Chrome without an address bar. One app works for every server; each person enters your server's address on the first start (see [Android app](../user/android-app.md) for the user side).

For Chrome to show the page fullscreen, your server has to prove that it trusts the app. It does that with a file, `/.well-known/assetlinks.json` (Digital Asset Links). Tsundoku serves this file by itself, with the package name and signing certificates of the official app. For the official app there is nothing to configure.

## What you need to provide

- **HTTPS with a valid certificate.** Chrome does not verify servers on plain HTTP or with self-signed certificates.
- **A reverse proxy that passes `/.well-known/assetlinks.json` to Tsundoku.** Do not intercept or rewrite that path. If another application on the same host serves `/.well-known/` (for example for certificate validation), route just `/.well-known/assetlinks.json` to Tsundoku. See [Reverse proxy and HTTPS](reverse-proxy.md).

## Check that it works

```sh
curl -i https://books.example.com/.well-known/assetlinks.json
```

The answer should be `200` with `Content-Type: application/json` and a list that contains the package `io.github.tsundoku_shelf.tsundoku` and its fingerprints. A `404` from Tsundoku means that this version knows no fingerprints yet; a page of another application means the proxy does not pass the path on.

Google offers a tester, the [Digital Asset Links tool](https://developers.google.com/digital-asset-links/tools/generator): enter your domain, the package name and a fingerprint, and it tells you whether the link is valid.

## Self-built apps and forks

If you build the app yourself or publish a fork under your own package name and signing key, tell the server about it:

| Variable | Meaning |
|---|---|
| `TSUNDOKU_ANDROID_CERT_FINGERPRINTS` | Comma separated SHA-256 fingerprints of your signing certificates, for example `AA:BB:...:FF` (32 bytes, upper or lower case). |
| `TSUNDOKU_ANDROID_PACKAGE` | The package name of your app, for example `com.example.tsundoku`. Optional if your app keeps the official package name. |

The fingerprints are added to the official ones. With `TSUNDOKU_ANDROID_PACKAGE`, the file gets a second entry for your package with the same fingerprints; the official entry stays. Both variables are listed in [Configuration](configuration.md).

You get the fingerprint of a key store with:

```sh
keytool -list -v -keystore my-release.jks
```

or from a built app with:

```sh
apksigner verify --print-certs app-release.apk
```

Use the `SHA-256` line. If you publish through Google Play with Play App Signing, use the fingerprint of the app signing key from the Play Console (**Test and release › App signing**), and add the upload key too if you also install builds signed with it.

## Changes do not show up

Chrome caches the verification on the phone. After you changed the setup, clear the app's data (**Settings › Apps › Tsundoku › Storage**) or reinstall the app, then start it again. If the address bar still shows, check the file with `curl` as above.
