# Devices: Kobo and OPDS

E-readers and reading apps connect to Tsundoku in two ways: **Kobo sync** for Kobo e-readers and an **OPDS catalog** for apps such as KOReader. Both are built in and always available. There is nothing to switch on in the admin area. What you provide is a reachable address (ideally HTTPS), and each person creates an app password per device.

## Before you start

1. Make Tsundoku reachable from where the device is, over **HTTPS** if it leaves your home network: [Reverse proxy and HTTPS](reverse-proxy.md). Do not expose the plain HTTP port; the Kobo token travels in the address and OPDS uses Basic authentication.
2. Set `TSUNDOKU_PUBLIC_URL` (for example `https://books.example.com`) if your proxy rewrites the `Host` header. Tsundoku builds the addresses it gives to Kobo devices from it, or else from the `Host` header and `X-Forwarded-Proto`.
3. Assign the right libraries to the person ([Users](users.md)). Devices see only what their owner may see, including the age limit.

## App passwords

Each device gets its own password so that one lost e-reader can be revoked alone. Every person creates theirs under **Account menu › My account › Devices** (**Reader apps and e-readers**), then **Add device** (German: **Kontomenü › Mein Konto › Geräte**, **Lese-Apps und E-Reader**, **Gerät hinzufügen**). Details are in [Sign-in and security](sign-in.md#app-passwords-for-opds-and-kobo).

The password is shown once. For an OPDS device the dialog also shows the catalog addresses; for a Kobo it shows the line for the Kobo's configuration.

## OPDS

| Standard | Address |
|---|---|
| OPDS 1.2 (Atom), works with nearly every app | `https://books.example.com/opds/v1.2/catalog` |
| OPDS 2.0 (JSON) | `https://books.example.com/opds/v2/catalog` |

`https://books.example.com/opds` redirects to the OPDS 1.2 catalog. In the app enter the person's **username** and the **app password** (not the account password) with HTTP Basic authentication. The catalog offers continue reading, recently added, libraries with series and volumes, search, downloads, and page streaming for CBZ, CBR and CB7 comics. Which apps work: [OPDS reference](../opds.md#apps).

## Kobo sync

1. The person adds a device of the type **Kobo e-reader** and may restrict it to some libraries. Tsundoku shows one line:

   ```
   api_endpoint=https://books.example.com/kobo/<token>
   ```

2. They connect the Kobo by USB, open `.kobo/Kobo/Kobo eReader.conf` and replace the `api_endpoint=` line under `[OneStoreServices]` with that line.
3. They eject the Kobo and start a sync.

What syncs: EPUB books (converted on the fly to KEPUB, also from a library with the target format KEPUB), covers, and reading progress both ways. Comics, manga, PDF, MOBI and AZW3 do not sync; convert them to EPUB first ([Conversion and naming](conversion.md)). The full list and the limits: [Kobo reference](../kobo.md).

### Server-side notes for Kobo

- **Header size.** Kobo requests can carry large headers. If sync fails with "400 Request Header Or Cookie Too Large" or a 502, raise the buffers of your proxy, see the [nginx example](reverse-proxy.md#nginx).
- **Store proxy.** The Kobo also asks its store for storefront data. By default Tsundoku passes those requests on to `storeapi.kobo.com` without your token or cookies, so a device with Kobo purchases keeps working. Set `TSUNDOKU_KOBO_STORE_PROXY=false` if Tsundoku should never contact Kobo; the store features of the device then do not work.
- **KEPUB cache.** Converted files are cached in `cache/kepub` in the data folder (limited to 2 GB).
- **Old firmware.** Very old Kobo firmware may not know recent certificate authorities; Let's Encrypt works on current firmware.
- **Stopping.** Deleting the device in Tsundoku stops updates. To stop syncing, the person restores the original line `api_endpoint=https://storeapi.kobo.com`. Books already on the device stay until removed there.
