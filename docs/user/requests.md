# Requests

Missing something on the shelf? Search for it and ask. Tsundoku looks for it, downloads it and puts it into the right library. You do not need to know where it comes from.

Requests only work if your admin has set up the download side of Tsundoku. If they have not, a notice says so (for example "Prowlarr is not set up"). Ask your admin in that case.

## Ask for a book

1. Open **Requests** in the navigation (the tab bar on a phone).
2. Type a **Title, author or ISBN** in the search field.
3. Optionally pick a **Type**: **All**, **Books**, **Manga** or **Comics**.
4. Choose **Search**. The matches come from the metadata sources your admin enabled, grouped as **Authors**, **Series**, **Books**, **Manga** and **Comics**. Use **Show** to narrow them down, or select an author to see only their works.
5. Choose **Request** on the match you want.

A match that is already in a library you can see shows **Already on the shelf**. One that someone has already asked for shows **Requested**, so nothing is requested twice.

If you see "No metadata source is enabled for this type", an admin has to switch some on first.

## Add a whole series

A series you do not have yet can be created straight from the search.

1. Search for its name. Series are marked with **Choose volumes** instead of **Request**: manga and comics in their own groups, book series under **Series**.
2. Choose **Choose volumes**. Tsundoku shows the known volumes with title and release date. Volumes that are already out are selected; for series with more than 50 volumes you select them yourself. Special volumes are in their own list and never selected for you.
3. Clear the volumes you do not want. You can request up to 200 at a time and the rest later on the series page. If no source knows the volumes, enter how many there are.
4. Pick the **Library** and the **Language**. Librarians and admins can also turn on **Fetch new volumes automatically**.
5. Choose **Create series and request … volumes**.

The series is on the shelf right away, still empty, and fills up as the volumes arrive. If your requests need approval, others see the series only once the first volume is approved. If all requests of such a series are denied or cancelled, it disappears again. Librarians and admins can create a series without requesting anything, and take a series without books off the shelf with **Remove series** in its menu.

Book series only appear if a source that knows series is enabled, for example Goodreads, Hardcover, buecherserien.de or Wikipedia. Ask your admin if you find none.

### A series card among the book results

Sometimes a series is only found as single books. Those are grouped under **Series** in a card such as "Series: Dune"; open it to see the volumes. **Request … volumes** on the card asks for all of them with one click, one after another, without opening it. Volumes that someone has already requested, or that are on the shelf, are left out. It covers only the volumes the search found, not necessarily the whole series. If something goes wrong, the button counts what is left, so you can choose it again.

### Collected editions

Tsundoku prefers single volumes. Omnibuses, box sets and other collected editions are folded away under **Collected editions** at the end of the results. They are not downloaded automatically for a single volume. A download that holds several single volumes is only taken when the volume is not available on its own.

## Follow your requests

Below the search, your requests are listed in tabs:

| Tab | Shows |
| --- | --- |
| **Open** | Requests that are still on their way |
| **Done** | Requests that finished: on the shelf, denied or cancelled |
| **Failed** | Requests where nothing could be fetched or imported |

Each request is a card with the cover, title, type, author, volume and when you asked. A status line tells you where it is.

| Status | Meaning |
| --- | --- |
| **Needs approval** | A librarian or admin has to approve it first. |
| **Approved** | Approved, waiting for the search. |
| **Searching** | Tsundoku is looking for a suitable release. If nothing fits yet, it keeps trying. A request for a volume only takes releases with that number. |
| **Downloading** | The download is running. You see the progress and the time left. |
| **Importing…** | The download is finished and is being put into the library. |
| **On the shelf** | Done. The book is in your library. |
| **Failed** | Nothing could be fetched. The card says why. |
| **Denied** | A librarian or admin said no. The card can show their reason. |
| **Cancelled** | The request was withdrawn. |

## What happens after you ask

1. **Approval.** Your request first waits for a librarian or admin to approve it. If your admin gave your account automatic approval, this step is skipped.
2. **Search and download.** Tsundoku searches for a fitting release, hands it to a download client and follows the progress.
3. **Import.** The finished download is named and sorted like the rest of the library and added to the matching library. The request turns to **On the shelf**.
4. **Read.** On the finished card, choose **Read** to open it, or **In the library** if the card cannot link to the book directly.

## Cancel, repeat, clear

- As long as a request is still on its way, you can withdraw it with **Cancel**. If it is already downloading or being imported, Tsundoku asks first: the download is stopped and removed, partly downloaded data is deleted, and the book is not added to the library.
- A denied, cancelled or failed request can be asked again with **Request again**.
- **Details** shows more about a request, such as who asked and when.
- Finished requests can be taken off the list with **Remove from list**, or all at once with **Clear finished** on the **Done** tab. The books stay in the library.

You only see your own requests. Librarians and admins see everyone's and decide on approvals.

## Missing volumes of a series

On a series page the header shows how many volumes you have, for example "6 of 10 on the shelf". If there are gaps:

- **Request missing (n)** asks for all missing volumes at once.
- A gap in the list of volumes is marked **Missing**, and has a **Request** button for that volume.
- Volumes that are coming out later show **Out** with the date.

After that, the volumes follow the same path as any other request. The message "2 volumes requested; they wait for approval." tells you if approval is still needed.

### All missing volumes at once

Librarians and admins: in the **Library** (or inside one library) set the **View** switch to **Gaps**. The page has up to three sections. The small strip in each row stands for the volumes: on the shelf, missing or requested. The **Media type** switch applies here too.

- **Missing:** series with volumes that are neither on the shelf nor requested, for example "Missing 3, 5–7". Sort them by **Title**, **Most missing** or **Almost complete**.
- **All requested:** series where everything that is missing has been requested and is not yet on the shelf.
- **Number of volumes unknown:** series where nobody has said yet how many volumes there are, so there is no telling whether something is missing. A dashed cell and "No. 4 skipped?" point at a number that is not on your shelf although later ones are.

In the first two sections:

- **Request** (or **Request 2**) asks for all missing volumes of that series. The arrow opens the list of volumes, where you can request one at a time or see how far a request is.
- The same rules as on the series page apply: special volumes, announced volumes and series marked as complete are not listed.

For series with an unknown number of volumes:

- **Look up volume numbers** asks your providers about all of them. This can take a while; the page updates itself for a few minutes.
- **Enter number** lets you type how many volumes the series has in total. Then the series moves up to **Missing**, or leaves the page if you have them all.
- The **⋯** menu looks up just this series, opens its volume list to edit it, or marks the series as complete (with **Undo** right after).

## Next

Continue with [Your account](account.md). The technical details are in the [requests reference](../requests.md).
