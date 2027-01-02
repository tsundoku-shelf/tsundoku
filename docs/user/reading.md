# Reading

Tsundoku reads in the browser. Books, manga, comics and PDFs open in the same full-screen reader: the page fills the screen and the menus stay out of the way until you need them.

## Opening a book

Choose **Read**, **Continue reading** or **Read again** on a volume or series page, or select a cover under **Continue reading** on the home page. The reader opens at the place where you stopped, on whichever device that was. A book you have finished opens from the start again.

Which reader you get depends on the file:

| Files | Reader |
| --- | --- |
| EPUB, MOBI, AZW3 | Text reader: text flows into pages or columns. |
| CBZ, CBR, CB7 | Page reader for manga and comics. |
| PDF | Page reader, with the pages of the document. |

A fixed-layout EPUB cannot be read in the browser yet. The reader then offers **Download file** instead.

![Reading a book](../screenshots/reader-book-paper.png)

## The menu bars

While you read, the bars are hidden. Tap or click the **middle** of the page, or press `M`, to show or hide them. On a phone the bars also hide when you turn a page.

- **Top bar**: back (**Close the reader**), the title with the chapter or page, and **Display settings**. The ribbon sets a **bookmark**, the pencil adds a **note**. The corner brackets switch to [full screen](#full-screen). In books and PDFs the bar also has **Contents** and **Search in book**, in comics on a wide screen **Bookmarks and notes**.
- **Bottom bar, books**: the progress track with chapter ticks. Drag it to jump through the book. You also see the page, the percentage and the time left in the chapter and in the book (estimates that get better as you read).
- **Bottom bar, comics and manga**: the reading direction, a strip of page thumbnails and the progress track.
- **On a phone** the bottom bar has a toolbar: **Contents**, **Search**, **Night** and **Display** for books, **Bookmarks**, **Pages**, **Night** and **View** for comics. Dragging the track shows a bubble with the page and chapter, or a thumbnail of the page you would land on.

## Full screen

The button with the corner brackets in the top bar, or `F`, hides the browser and system bars around the reader. The choice is remembered: the next book you open goes full screen too. Leave it with the button, with `Esc`, or on Android by swiping from the edge or with the back button. Leaving with `Esc` or a system gesture does not change what is remembered. On a phone, the pages then use the whole screen, including the area beside a camera cutout, while text and buttons stay clear of it.

There is no such button on an iPhone, because Safari does not allow full screen there. Add Tsundoku to the home screen to at least lose the browser bars.

## Screen stays on

While a book, comic or PDF is open, the screen does not dim or turn off. After 15 minutes without touching anything (no tap, scroll or key) it may turn off as usual; the next touch keeps it on again.

This needs HTTPS and a current browser. On an iPhone or iPad that is iOS 16.4 or newer in Safari, and iOS 18.4 or newer if Tsundoku is installed on the home screen. The battery saver of a device can prevent it.

## Night light

If the lowest brightness of your screen is still too bright, the night light makes the reader darker and warmer. Open it with the moon: in the top bar, or **Night** in the toolbar on a phone.

- The switch turns it on and off. **Darker** and **Warmer** set how much. The page changes while you move the sliders. Menus stay a bit brighter than the page, so that you can still read them.
- With a finger or a pen you can also swipe up or down along the **left edge** of the page: down is darker, up is brighter. This does not work in webtoons and in books with the **Scroll** view (they scroll there), while a page is zoomed in, or while you select text in a PDF.
- **Turn on by itself in the evening**: choose **By time** and set the times. If you switch the light by hand, that holds until the next of these two times.

A web page cannot change the real brightness of your screen. The night light only makes the picture darker. The settings are remembered on each device. Outside the reader nothing is darkened.

## Scrolled reading

In books with the **Scroll** view and in webtoons (vertical), a slim bar below the text or pages fills as you scroll. It never covers the content. In books it shows the percentage or the time left, as set in **Status line**; **Off** hides it. See [Reader settings](reader-settings.md#books).

## Read aloud

Books (EPUB, MOBI, AZW3) can be read to you by a voice of your device or of your server. Select **Read aloud** in the top bar, or in the toolbar on a phone, or press `R`. Reading starts at the first sentence of the page, the spoken sentence is highlighted and the pages turn by themselves. It runs on through the following chapters to the end of the book.

A small bar at the bottom has **Previous sentence**, play and pause, **Next sentence**, the speed (0.7× to 2.0×), the voice and a button to stop. `R` pauses and resumes. After a pause the sentence is spoken again from its beginning. If you turn the page or jump somewhere while it reads, it goes on from the new page. Looking up a word, writing a note or opening the contents, search or settings pauses it; press play to continue. The screen stays on meanwhile.

Speed and voice are remembered on each device. Only voices for the language of the book are listed. If your device names none for it while the server has voices, **Device default** lets the device pick one itself. A chapter that the book wrongly marks as another language is still read in the book's language.

### Server voices

If your administrator has set up the [voice service](../admin/read-aloud.md), its voices are listed first, under **Server**, and are used unless you pick another one. They sound more natural: they read several sentences in one go, while highlighting and skipping still work sentence by sentence. In German and English, server voices that run without a graphics card also whisper or raise their voice where the text says so, as in "he whispered". The first sentences can take a few seconds; meanwhile the play button turns. Without a graphics card on the server there may be short pauses later on, too. The text is sent to your own server only. Without a connection, only the voices of your device are offered, and the voice of a [narrated book](#narrated-books) you saved. If a server voice fails, you are asked to retry, or you pick another voice, which starts reading right away. Tsundoku never changes to another voice by itself.

Server voices also work where the browser cannot speak itself. That should include the Android app, which has not been tried on a device yet.

### Narrated books

A librarian or administrator can have a whole book read ahead of time by a server voice. It is then ready without pauses, and you can take it with you:

1. On the page of the book, choose **Narrate** and pick a voice. The play button next to it reads you a short piece of the book as a sample. Then start. Before you start you see roughly how long the book is to listen to and how much space it takes on the server. The button then shows the progress; choose it to see the time left or to stop. A stopped narration can be continued later.
2. Everyone who may read the book can listen to it. You need not wait for the end: choose **Read aloud** while it is still being narrated, and the finished part plays at once. If you go beyond it, the narration waits and the server makes your part first.
3. When it is finished, the button says **Narrated**.
4. To listen without a connection, [save the book with its audio](offline.md#listen-offline).

Without a graphics card on the server this takes hours. You can close the page meanwhile. Whoever is listening right now goes first, so the narration waits for them. It stays on the server until somebody deletes it.

A book narrated with an earlier version of Tsundoku sounds better when narrated again: delete the narration and start anew. Until then, a saved copy still plays offline; with a connection the server reads the text anew.

If the text of the book is changed afterwards, sentences the narration does not know are read by the server again, or offline by a voice of your device; without one they are skipped. To renew the narration, delete it and start again.

### Device voices

These are the voices installed on your device, so they differ from device to device, and so does how natural they sound. To get better or more voices:

- **Android**: in the system settings, look for **Text-to-speech output**, then install voice data for the language or choose another speech engine.
- **iPhone and iPad**: **Settings**, **Accessibility**, **Spoken Content**, **Voices**.
- **Windows**: **Settings**, **Time & language**, **Speech**, then add voices.

Restart the browser if a new voice is missing from the list.

The text stays on your device, unless the voice is listed as **Online**: such a voice needs the internet, and the text it reads is sent to the company that provides it.

The button is missing where neither the browser can speak nor the server has a voice for the book's language.

## Turning pages

| Action | Result |
| --- | --- |
| Tap or click the **right** side (30 % of the width) | Next page |
| Tap or click the **left** side (30 % of the width) | Previous page |
| Tap or click the **middle** (40 %) | Show or hide the bars |
| Swipe, or drag a page corner | Turn the page; let go past the middle, or flick, to complete the turn |
| Mouse wheel (books) | One page per scroll |

For right-to-left reading (manga) the sides swap: tap the left side for the next page, and swipe right.

### Keyboard

| Key | Action |
| --- | --- |
| `→` and `←` | Next and previous page (swapped for right-to-left) |
| `↓` or `Page Down` or `Space` | Next page |
| `↑` or `Page Up` or `Shift` + `Space` | Previous page |
| `Home` and `End` | First and last page (comics and PDFs) |
| `B` | Set or remove a bookmark |
| `N` | Add a note to the page |
| `R` | Read aloud: start, pause and resume (books) |
| `M` | Show or hide the bars |
| `F` | Full screen on or off |
| `Esc` | Close the open panel or sheet, then hide the bars, then stop reading aloud |

Keys do not turn pages while you type in a field or while a page is zoomed in. In a webtoon (vertical) the page scrolls with the usual keys instead.

How the page changes (curl, slide or instantly) is a setting. See [Reader settings](reader-settings.md#page-turning).

## Two-page spreads

On a wide screen, comics and manga show **two pages side by side** like an open book, and so do books with two columns. The two pages meet at the spine, so artwork that runs across both pages stays in one piece. Landscape pages, such as a double-page artwork, are shown across both sides on their own.

You control this with **Pages** (**Single**, **Double**, **Automatic**) and **Show cover alone**. See [Reader settings](reader-settings.md#manga-and-comics).

On a phone held upright you see one page per screen. A two-page artwork is shown whole, scaled down, or split into its two halves, depending on **Two-page art in portrait**.

![Reading a comic](../screenshots/reader-comic-paper.png)

## Zooming on a phone

On a phone held upright, comics and manga can be zoomed:

- Pinch with two fingers.
- Double tap in the middle of the page to zoom in, and double tap again to zoom out.
- When zoomed in, drag with one finger to move the page. Page turning is paused until you zoom out.

## Contents and search

- **Contents** opens the table of contents of a book or PDF. Select an entry to jump there. A book without chapters says "This book has no table of contents."
- **Search in book** searches the text of the whole book. Select a result to jump to it.
- **Pages** (comics and PDFs) shows thumbnails in reading order. On a wide screen this is the strip in the bottom bar; on a phone, the **Pages** sheet with a grid. Select a page to go there.
- **Select text** (PDF) lets you select and copy text. Page turning is paused until you switch it off again.

The contents panel also has the tabs **Bookmarks** and **Notes**, see [Bookmarks and notes](#bookmarks-and-notes).

Looking up words in a book is covered in [Dictionary](dictionary.md).

## Bookmarks and notes

Bookmarks and notes work in books, comics and PDFs. They are private: nobody else who uses the library sees them.

- **Bookmark**: select the ribbon in the top bar or press `B`. A ribbon hangs from the top of the page once the bars are hidden. Do the same again to remove it. In a webtoon (vertical) and in books with the **Scroll** view only the button shows the bookmark.
- **Note on a page**: select the pencil in the top bar or press `N`, write and choose **Save**. A small pencil at the top of the page shows that there is a note; select it to read the note.
- **Note on a passage** (books): double-click a word, or press and hold it on a touch screen, and choose **Note** on the dictionary card. Pick **Word**, **Sentence** or **Paragraph**. The passage stays highlighted; select it to open the note.

An open note can be changed with **Edit** or deleted. `Ctrl` + `Enter` saves, `Esc` closes. If you have written something, the reader asks before it throws it away.

All bookmarks and notes of the book are in the tabs **Bookmarks** and **Notes** of the contents panel. In comics, open them with the list button in the top bar, or with **Bookmarks** in the toolbar on a phone. Select an entry to go there. After removing a bookmark or deleting a note you have a few seconds to choose **Undo**.

In books they stay with the text, so they are still in the right place after you change the font or its size. They are stored with your account and appear on your other devices. What you add offline is sent when you are back online.

## Deleting a second cover

Some files carry their cover twice. Librarians and administrators can remove the second one while reading: when page 2 is on screen, open the menu bars and tap "Delete cover on page 2" below the top bar. Compare the two pictures and confirm with "Delete page". The page is removed from the file for everybody, and the book is loaded again. In an EPUB the button only appears when page 2 is a page with a single picture.

To take it back, tap "Undo" in the line at the bottom. Later you can restore the original in the conversion history, as long as the library keeps originals.

Limits:

- The library must be managed; in a read-only library Tsundoku does not change files.
- Only CBZ and EPUB files can be changed. CBR and CB7 must be converted to CBZ first. PDFs are not offered.
- If the library does not keep originals, this cannot be undone. The confirmation says so.
- Bookmarks, notes and reading positions of everybody move along with the pages.
- Copies downloaded for offline reading on other devices must be downloaded again.
- You need a connection.

## Progress and sync

Tsundoku saves your place as you read: shortly after each page turn, and right away when you leave the reader or switch to another app. Your position is stored on the server with your account.

- A book counts as started only after it has been open for a minute. If you only look in briefly, it stays unread, or finished if you had finished it, and opens at the beginning again.
- Open the same book on another device and it continues where you stopped.
- **Continue reading** on the home page, the progress bars on the shelves and the percentage on the volume page all use this progress.
- If you read offline, your position is kept on the device and sent when you are back online. If two devices disagree, the reading that happened last wins. See [Offline reading](offline.md#progress-sync).
- You can mark a volume as read or unread yourself. See [Library](library.md#a-volume).

If you use a Kobo, its reading progress is exchanged with the web reader too. See [E-readers and reading apps](e-readers.md).

## Next

Continue with [Reader settings](reader-settings.md). For how the reader is built, see the [reader reference](../reader.md).
