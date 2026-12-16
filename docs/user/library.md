# Library

The **Library** is where your books, manga and comics live. This page explains how it is organised and how to find what you want to read.

## Libraries, series and volumes

- A **library** is a collection set up by an admin, for example "Novels" or "Manga". Each library holds one kind of media: **Books**, **Manga** or **Comics**. The kind decides which reader opens a file and which [reader settings](reader-settings.md) apply.
- A **series** groups the **volumes** that belong together (for a manga, volume 1 to 20). A **standalone volume** is a book without a series.
- You only see the libraries your admin shared with you.

## The bookshelf

Select **Library** to see all your libraries as shelves, one row per library. The row heading shows the library name with the number of series and volumes; select it to open that library.

![The shelf](../screenshots/shelf-paper.png)

- Series stand as bundles of spines, standalone volumes face out. A small tag under an item tells whether it is new, started or read.
- If you have libraries of more than one kind, the **Media type** switch (**All**, **Books**, **Manga**, **Comics**) narrows the shelves down.
- Inside a library, the **View** switch changes between **Shelf** and **Authors** (when the library has authors).
- The **Authors** view lists authors with a letter index (**Jump to a letter**). Select an author for a page with their portrait, biography and all their works in your libraries.

## Sorting

Next to the search field, a select and a button sort the shelves. The button flips the direction.

| Sort | Orders by |
| --- | --- |
| **Title** | The title, ignoring leading articles |
| **Author** | The author |
| **Recently added** | When it arrived on the shelf, newest first |
| **Recently read** | When you last read it, most recent first |
| **Release year** | The year of release, newest first |

Items without a value (no author, never read, no year) always come last. Your choice is saved per library and follows you to your other devices. While a search is active the sort control is hidden, because results have their own order. More detail is in [Library shelves](../library.md).

## A series

Select a series to open its page.

- The header shows the cover, title, authors and how many volumes you have read, with one main button: **Start reading**, **Continue reading** or **Read again**.
- Below, the volumes stand on shelf boards with their volume number. A progress bar marks the volume you are reading and a check mark the finished ones. **View** switches between **Shelf** and **List**.
- Long series are split into ranges such as "Volumes 1–20"; **More volumes** shows the rest.
- The "⋯" menu has **Mark all as read** and **Mark all as unread**. The latter asks first, because it discards your reading progress for all volumes.
- If the series has gaps, the header shows how many volumes you have, and a button lets you ask for the missing ones. See [Requests](requests.md).

![A series page](../screenshots/series-paper.png)

### Editing volumes

Librarians and admins can keep the volume list of a series by hand: **⋯ > Edit volumes**. The sheet lists every volume with number, title, author, release date and status, and has the volume count of the series on top.

- Values you enter are marked **By hand**. They take precedence over what providers say and survive every metadata run and rescan. The arrow next to a value brings back the provider's value.
- Volumes that are on your shelf are edited in the book itself, exactly as in the metadata editor: the changed fields become manual and locked, and managed libraries write them into the file.
- **Add volume** and **Volumes up to No. n** add volumes that no provider lists, for example announced ones. They count as known volumes, even beyond the volume count.
- A wrong provider volume (a box set, say) can be hidden from its menu. It is then no gap and not listed; **Hidden** at the bottom shows it again.

## A volume

Select a volume to see its details: cover, summary, genres and a row of facts such as authors, publisher, release date, page count, format, file size, ISBN, language and age rating.

- The main button is **Read**, **Continue reading** or **Read again**, depending on your progress. A line shows how much you have read ("42% read"), or **Unread** or **Finished**.
- **Mark as read** and **Mark as unread** set the state by hand. Finished means 99.9 % or more; marking a book as unread discards its progress.
- The arrows to the previous and next volume jump through the series.
- **Save offline** puts the volume on your device. See [Offline reading](offline.md).

![A volume](../screenshots/book-paper.png)

## Search

Type into the search field on the library page or inside a library. Results appear as you type, as a **Series** section and a **Volumes** section.

- On the Library page the search covers every library you can see, and follows the media type switch. Inside a library it covers that library only.
- Press `/` anywhere to jump into the field, and `Esc` to clear it.
- Series are found by title, original and alternative titles, authors, genres, tags and publisher. Volumes by title, authors, the title of their series, ISBN and publisher.
- Every word must match, each as the beginning of a word: "dra rid" finds "Dragon Rider". Capitals and accents are ignored. A number with ten or more digits is treated as an ISBN.
- The text stays in the address, so the back button returns to your results.

The search looks at the metadata of your library, not at the text inside books. To search inside a book, use the search in the [reader](reading.md#contents-and-search). Technical details are in [Library search](../search.md).

## Next

Continue with [Reading](reading.md).
