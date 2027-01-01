# Offline reading

Tsundoku can be installed like an app on your phone, tablet or computer. Books you save on the device can be read without a connection, for example on a train or a flight. Your progress is sent to the server when you are back online.

## Install the app

Installing needs a server address that starts with `https://`. Ask your admin if the button below does not appear.

| Where | How |
| --- | --- |
| Android (Chrome, Edge, Samsung Internet) | The site offers the [Android app](android-app.md) instead: choose **Android app** in the account menu. The app needs no Chrome and keeps the books you save for offline reading in the app itself. After an update from app 1.x, sign in again once and save them again. |
| iPhone and iPad (Safari) | Safari has no install dialog. Choose **Install app** in the account menu, or **Show how** on the card on the home page, and follow the steps: tap Share, then "Add to Home Screen", then "Add". |
| Computer (Chrome, Edge) | Use the install icon in the address bar, or **Install app** in the account menu. |

On a phone the home page shows a card, **Install Tsundoku**, with the same buttons. Choose **Dismiss** to hide it; Tsundoku remembers that. Once the app is installed, the menu entry and the card disappear.

Installed, Tsundoku opens in its own window without browser bars, and the app icon has a shortcut to **On this device**.

## Save books for offline reading

- **On a volume page**, choose **Save offline** next to **Read**. It shows the progress while downloading, and **Cancel download** stops it. When it is done the button reads **On this device**; use it to **Remove from this device** again. If the file on the server changed in the meantime, the button offers **Update offline copy**.
- **On a series page**, choose **Save unread volumes offline** to download every volume you have not finished. The series shows one overall progress, and then **Unread volumes on this device**. This also turns on downloading new volumes of the series, see below.

Downloads run one after another. If the device runs out of space, the download stops with the message "Not enough storage space on this device."

You can save EPUB, MOBI, AZW3, PDF, CBZ, CBR and CB7 files. Comic volumes can be large, so check your space.

### New volumes download by themselves

In the **⋯** menu of a series, **Save new volumes offline** shows a check mark when it is on for this device. **Save unread volumes offline** turns it on as well. Turned on by itself, it only takes volumes added from then on. To turn it off, choose it again, or turn off the switch of the series under **Download new volumes** on **On this device**. Saved books stay. Cancelling a running download of the series does not turn it off. It is separate from **Fetch new volumes automatically** on the series page, which gets new volumes onto the server.

Never downloaded by itself: volumes you removed (by hand or with **Remove read books automatically**), downloads you cancelled, and volumes that are already read when Tsundoku first sees them. Narrations are not downloaded either.

- **Only while the app is open** and online. Tsundoku looks when it starts, when you return to it and now and then while it is visible. Nothing is downloaded while it is closed, because iPhones, the Android app and Firefox do not let web apps do that.
- **Wi-Fi**: by default new volumes wait on mobile data or with data saving. **Also over mobile data** under **Automatic** on **On this device** changes that. Where the browser does not tell what kind of connection it is (iPhone, Firefox and most computers), they load over any connection.
- **Full storage**: a volume that does not fit is not started and waits until there is room. A failed download is tried again a day later, at most three times.
- **Signing out** turns it off for all series.

### Listen offline

If a book is [narrated](reading.md#narrated-books), **Save offline** asks whether you want the book with the narration or only the book, each with its size. An hour of audio takes about 36 MB, a novel often 300 to 400 MB. For a book you have already saved, choose **Also save the narration**.

In the reader, choose **Read aloud** as usual. To get the space back and keep the book, choose **Narrated** on the page of the book, then **Remove** next to the size on this device.

## On this device

Open the account menu and choose **On this device**.

The saved books are grouped by series, in alphabetical order with the volumes by number; books without a series are under **Single books**. A series heading leads to the series and shows how many volumes it has on the device and their size. For a series whose new volumes are downloaded it also says **Downloading new volumes**, or why something is waiting. Select a book to read it; the button next to it removes it from the device. Running and failed downloads are listed above under **Downloads**.

The settings are in a column on the right. On narrower screens and phones, open them with the **Settings** button at the top; the storage used and free is shown below the title.

- **Storage**: how much space is used and about how much is still free, and **Remove all**.
- **Synchronisation**: how many reading positions still wait to be sent, with **Synchronise now**, or just "Everything is synchronised".
- **Automatic**: **Remove read books automatically**, a switch for this device, off by default, and **Also over mobile data** if you have series that download new volumes.
- **Download new volumes**: those series, with the last check or why something is waiting, each with a switch. A series you turn off stays listed until you leave the page, so you can turn it on again without losing anything.

With the switch on, a saved book is removed from the device once you have finished and closed it, also if you finished it on another device. If you mark a saved book as read yourself on this device, a question at the bottom asks whether to remove it here too; it stays until you answer. A saved narration is removed with it. Nothing is deleted on the server. Removing happens while the device is online. New volumes are only downloaded by themselves for series where you turned that on. If some saved books are already read when you turn the switch on, Tsundoku asks whether to remove them now or keep them. A book you keep, or save after you have read it, stays until you read it to the end again.

## What works offline

| Works without a connection | Needs a connection |
| --- | --- |
| Reading saved books, with contents, search in the book and page turning | Browsing the library, search and requests |
| Listening to narrated books you saved with their audio | Starting a narration, and all other server voices |
| Your reading progress, kept on the device | Changing reader settings: they are not saved while offline |
| **On this device**, to open and remove saved books | Opening books you did not save |

If you start the app without a connection and have saved books, Tsundoku opens a small offline view with an "You are offline. Books saved on this device can still be read." notice, **On this device** and the reader. When the connection returns, the app loads normally again.

Looking up words needs the server and does not work offline.

## Progress sync

While you are offline, the reader keeps your latest position of each book on the device. It is sent to the server when the app starts, when the device goes online and when you return to the app. If you read the same book on another device in the meantime, the reading that happened last wins, so an old offline position never overwrites newer progress. This depends on the clock of your device being roughly right.

## Good to know

- **Signing out removes everything.** Saved books and unsent positions are deleted from the device when you sign out, or when another user signs in on it. On a shared device, remember this.
- **Browsers can free space.** If you do not use the site for a long time, your browser may clear its storage. On an iPhone, open the app now and then, and check **On this device** before a trip.
- A book is saved as it is on the server at that moment. After a later change you can use **Update offline copy**.

For the technical background see the [offline reference](../offline.md).
