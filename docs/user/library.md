# Library

The **Library** is where your books, manga and comics live. This page explains how it is organised and how to find what you want to read.

## Libraries, series and volumes

- A **library** is a collection set up by an admin, for example "Novels" or "Manga". Each library holds one kind of media: **Books**, **Manga** or **Comics**. The kind decides which reader opens a file and which [reader settings](reader-settings.md) apply.
- A **series** groups the **volumes** that belong together (for a manga, volume 1 to 20). A **standalone volume** is a book without a series.
- You only see the libraries your admin shared with you.

## The bookshelf

Select **Library** to see all your libraries as shelves, one row per library. The row heading shows the library name with the number of series and volumes; select it to open that library.

![The shelf](../screenshots/shelf-paper.png)

- Series stand as bundles of spines, standalone volumes face out. A small tag under an item carries the author, the volume number or the number of volumes; it also marks the item as read (see [Marking as read](#marking-as-read)). A ribbon marks a book you are reading, also a volume inside a series bundle.
- If you have libraries of more than one kind, the **Media type** switch (**All**, **Books**, **Manga**, **Comics**) narrows the shelves down.
- The **View** switch changes between **Shelf** and **Authors** (when there are authors), both on this page and inside a single library. On this page the **Authors** view lists the authors of all your libraries, each one once with the numbers added up, and follows the **Media type** switch.
- For librarians and admins, the **View** switch also offers **Gaps**: all series with missing volumes, to request from one place, and those whose number of volumes is unknown (see [Requests](requests.md#all-missing-volumes-at-once)).
- The **Authors** view lists authors with a letter index (**Jump to a letter**). Select an author for a page with their portrait, biography and all their works in your libraries.

## Marking as read

Tap the tag under an item to mark it as read; tap it again to mark it as unread. The ring in front of the text is empty while the item is unread or partly read, and shows a check mark once it is read.

- Under a standalone book or a one-shot the tag marks that book, under a series bundle **all** volumes of the series (a partly read series becomes read), on a series page that volume.
- The series page also has the toggle next to "x of y read", for the whole series, and the list view has it in each row.
- After each tap a message appears for a few seconds with **Undo**. It restores the previous state, including the places where you stopped reading. Without it, marking as unread discards your progress. The message stays while the pointer is on it.
- On the home page the same kind of label marks a single book: it reads **Read** or **Unread**, and under a cover on a shelf it shows the volume or the author (the file format under **More by** an author). The book stays in place until you open **Home** again; **Undo** works there too.
- Search results have no toggle.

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

## Hiding read books

The eye button next to the sort control hides what you have read, and shows it again with another click. The setting is off at first, is saved per library and for the overview page, and follows you to your other devices.

Hidden are read standalone volumes and series in which you have read every volume on the shelf. A series you have only partly read stays. When a new volume arrives for a hidden series, the series returns. The page says how many entries are hidden. The search, the authors and the series pages still show everything.

## Boards

Boards are shelves of your own, such as favourites or the books for a holiday. A board holds series, single volumes and standalone books from all libraries. Only you see your boards. Choose **Boards** next to **Shelf** in the library.

- **New board** at the bottom creates a board. Names have up to 60 characters.
- The **plus** of a board opens a search; tick everything that should stand on it. Or use **Add to a board** on the page of a series or a book (**Board** on a phone) and tick the boards. A one-shot always goes on a board as its series.
- A single volume of a series stands with its cover, captioned with the series and its number, and leads to that volume.
- The **⋯** menu renames or deletes a board, moves it up or down, and **Arrange entries** changes the order: drag an entry by its handle or use the arrows. There you can also take entries off. Deleting a board or taking something off leaves the books in the library.
- Sorting offers **Custom**, your own order, in addition to the usual fields. The eye button and the media type filter work here too.

## A series

Select a series to open its page.

- The header shows the cover, title, authors and how many volumes you have read, with one main button: **Start reading**, **Continue reading** or **Read again**.
- Below, the volumes stand on shelf boards with their volume number. A progress bar marks the volume you are reading and a check mark in the tag the finished ones. **View** switches between **Shelf** and **List**.
- Long series are split into ranges such as "Volumes 1–20"; **More volumes** shows the rest.
- The "⋯" menu has **Mark all as read** (while something is unread) and **Mark all as unread** (once anything is started), so a partly read series offers both. The latter asks first, because it discards your reading progress for all volumes.
- Librarians and admins find **Check for new volumes** in the "⋯" menu. It looks for new files in the folders of this series only. Deleted files are only removed by the regular library scan. If a file is in the folder but cannot be opened, the page tells you so.
- If the series has gaps, the header shows how many volumes you have, and a button lets you ask for the missing ones. See [Requests](requests.md).

![A series page](../screenshots/series-paper.png)

### Editing volumes

Librarians and admins can keep the volume list of a series by hand: **⋯ > Edit volumes**. The sheet lists every volume with number, title, author, release date and status, and has the volume count of the series on top.

- Values you enter are marked **By hand**. They take precedence over what providers say and survive every metadata run and rescan. The arrow next to a value brings back the provider's value.
- Volumes that are on your shelf are edited in the book itself, exactly as in the metadata editor: the changed fields become manual and locked, and managed libraries write them into the file.
- **Add volume** and **Volumes up to No. n** add volumes that no provider lists, for example announced ones. They count as known volumes, even beyond the volume count.
- A wrong provider volume (a box set, say) can be hidden from its menu. It is then no gap and not listed; **Hidden** at the bottom shows it again.

### Taking provider values field by field

Librarians and admins can choose which values to take from a provider instead of letting it fill only the empty fields.

- **Compare and take.** In the metadata editor, **Identify** searches the providers. **Take this hit** opens a sheet that lists every field the provider offers: your current value, an arrow and the new one, each with a checkbox. **Only differences** hides fields that are equal already; **All fields** shows them. **Only empty**, **All** and **None** set the checkboxes quickly. Fields that are empty or came from a provider are checked at first; values from your files or your own edits are not. A locked field cannot be checked until you unlock it. For lists such as genres you can **Replace** or **Add** to the current entries. **Take** applies the checked fields; the others stay as they are, also at the next refresh.
- **Search one field.** The magnifier next to a field in the editor asks all providers for just this field, for example the year or the summary. Equal values are combined, and the card shows which providers agree. **Take** writes only this field and nothing else.
- A value you took shows the provider's name as its origin and is not replaced by later refreshes. The arrow next to the field brings it back under the providers' control.

## A volume

Select a volume to see its details: cover, summary, genres and a row of facts such as authors, publisher, release date, page count, format, file size, ISBN, language and age rating. The page count is read from the file and cannot be edited; for e-books whose text has no fixed pages it is an estimate, shown as "about 350".

- The main button is **Read**, **Continue reading** or **Read again**, depending on your progress. A line shows how much you have read ("42% read"), or **Unread** or **Finished**.
- **Mark as read** and **Mark as unread** set the state by hand. Finished means 99.9 % or more; marking a book as unread discards its progress.
- The arrows to the previous and next volume jump through the series.
- Librarians and admins can put the book into a series with **Add to series** or **Change series**. The volume picker there lists all volumes of the series that no other book takes, including special and hidden ones.
- **Save offline** puts the volume on your device. See [Offline reading](offline.md).

![A volume](../screenshots/book-paper.png)

## Authors

Every author has a page with their portrait, biography and all their works. Librarians and admins can correct authors there. Authors are shared by all libraries, so a librarian can only change an author whose works are all in libraries they can access; for any other author only an admin can edit, merge or change the portrait.

- **Edit** changes the name, the sort name (how the author is filed in the A to Z list, usually "Last, First"), birth and death, website and biography. If you change the name, the old one is kept as an **other spelling**.
- Spellings that only differ in the order of the words, such as "Stephen King" and "King, Stephen", are merged automatically; nothing to click. Which form is shown is a setting of each library (**Author names** in the library's settings: *First Last* or *Last, First*). It also decides how author folders and file names are written in managed libraries.
- **Merge…** joins authors that are listed twice, such as "FURUDATE Haruichi", "Haruichi Furudate" and "Furudate, Haruichi". The sheet starts with *Likely the same person*: authors whose name has the same words in any order, ignoring case, accents and punctuation, and authors with the same surname whose initials fit ("J. R. R. Tolkien" and "John Ronald Reuel Tolkien", marked *Initials*). Similar spellings such as "Marc-Uwe Kling" and "Mark-Uwe Kling", missing middle names and small typos are suggested too, marked *Similar spelling*. Any other author can be found with the search field. Select one or more, choose which spelling stays as the name, and confirm. Their series and volumes move to the remaining author, empty fields (biography, dates, website, portrait) are filled from the merged authors, and their names become other spellings.
- If you rename an author to a name another author already has, Tsundoku says so and offers to merge the two instead.
- In the authors view of a library, a line such as "3 authors may be listed twice" appears for librarians when there are likely duplicates. **Review** lists the groups with a merge for each.
- **Other spellings** are listed in the edit sheet; remove one with its **x**. Files that still carry a removed spelling create their own author again at the next scan.

Other spellings are why a merge lasts. When a scan or a metadata lookup meets one of the names, it files the work under the remaining author instead of creating the duplicate again. This works in every library, including read-only ones: Tsundoku only changes its database there and never touches your files.

In libraries that Tsundoku [manages](../admin/first-steps.md) with writing to files switched on, the new name is also written into the books (EPUB, CBZ), `series.nfo` and `author.nfo` shortly after the change, as with other metadata edits. Folders and file names are not renamed. If your folders carry the author's name, run **Organise** on the library afterwards (see [Converting and organising](../admin/conversion.md#organise-an-existing-collection)).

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
