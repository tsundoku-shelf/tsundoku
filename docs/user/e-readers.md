# E-readers and reading apps

You do not have to read in the browser. Tsundoku can feed a **Kobo** e-reader directly, and it speaks **OPDS**, the standard that many reading apps use to browse a library and download books.

Neither can sign in the way a browser does. Instead, each device gets its own **app password**. It only works for the catalog or the Kobo sync, never to sign in to the web app, so if a device is lost you revoke just that password.

## Create an app password

1. Open the account menu, choose **My account**, then the **Devices** section.
2. Under **Reader apps and e-readers**, choose **Add device**.
3. Choose the **Type of device**: **Reading app (OPDS)** or **Kobo e-reader**.
4. Give it a **Name** so you recognise it later, for example "KOReader on Pocketbook".
5. For a Kobo you can pick **Libraries** to limit what is synced. Without a pick, all your book libraries are synced.
6. Choose **Create**.

The next screen, **Device added**, shows what you need to type into the device. **Copy the password now.** It is shown only once and cannot be displayed again. If you lose it, revoke the device and create a new one.

Each device appears in the list with its type, when it was created, and when and from where it was last used. **Revoke** removes it (the app asks "Really revoke?").

## Kobo

Tsundoku acts as the store your Kobo syncs with. It delivers your EPUB books with their covers, and reading progress goes both ways.

1. Create a device of the type **Kobo e-reader**, as above.
2. Tsundoku shows one line, **Line for the Kobo configuration**, that looks like this:

   ```
   api_endpoint=https://books.example.com/kobo/<token>
   ```

3. Connect the Kobo to your computer with a USB cable.
4. Open the file `.kobo/Kobo/Kobo eReader.conf` in a text editor. The `.kobo` folder is hidden.
5. In the section `[OneStoreServices]`, replace the `api_endpoint` line with the line Tsundoku showed.
6. Eject the Kobo safely and start a sync from its home screen.

Your books appear after a moment. Large libraries are delivered in batches of 100 per sync.

Good to know:

- The token in the line is the password of the device. Anyone who has it can read what the device may read, so keep it private. Use an HTTPS address if you can, because the token is part of the address.
- Only **EPUB** books are synced. Comics, manga, PDF, MOBI and AZW3 are not.
- A book that you delete in Tsundoku, or that is no longer visible to you, is removed from the Kobo with the next sync.
- Progress made on the Kobo shows up in the web reader and the other way round. A position made in the web reader reaches the Kobo as a percentage, so a book may open at its start with the percentage shown.
- To stop syncing, **Revoke** the device and restore the original line `api_endpoint=https://storeapi.kobo.com` in `Kobo eReader.conf`. Books already on the device stay until you remove them there.

More details, for example on HTTPS and the Kobo store, are in the [Kobo sync reference](../kobo.md).

## OPDS apps

Many apps can browse an OPDS catalog: for example **KOReader** (e-readers and Android), **Moon+ Reader** (Android), **Librera** (Android and iOS), **Panels** and **Chunky** (iPhone and iPad) and **Thorium Reader** (Windows, macOS, Linux). Not every combination has been tested. Create a device of the type **Reading app (OPDS)**. The result screen shows the catalog addresses and the password.

The steps differ a little from app to app, but they are always the same idea:

1. In the app, add a new catalog (often called "OPDS catalog", "Online catalog" or "Network library").
2. Enter the **catalog address**:

   | Standard | Address |
   | --- | --- |
   | OPDS 1.2, works with nearly every app | `https://books.example.com/opds/v1.2/catalog` |
   | OPDS 2.0 | `https://books.example.com/opds/v2/catalog` |

   Replace `books.example.com` with the address of your server. Start with OPDS 1.2; try 2.0 if the app asks for it (Thorium does).
3. Enter your Tsundoku **username** and, as the password, the **app password** you just created. Your normal password does not work here.
4. Open the catalog and browse.

What you find in the catalog:

- **Continue reading**: books you started and have not finished.
- **Recently added**: the newest books.
- Your **libraries**, then their series, then the volumes. Books without a series are under "Books without series".
- **Search** by series title, book title and author.

You only see what you may see in the web app. Each book has a download link in its format (EPUB, PDF, CBZ and so on). Apps such as Panels and Chunky can also read comics page by page without downloading the whole file. Reading in an OPDS app does not change your progress in Tsundoku.

If an app cannot open the catalog, check the address, try the other OPDS standard, make sure you used the app password, and check that your server is reachable over HTTPS from the device. More detail is in the [OPDS reference](../opds.md).

## Next

Back to the [overview](index.md).
