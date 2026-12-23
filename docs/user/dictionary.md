# Dictionary

While reading a book you can look up a word, a bit like on an e-reader. The dictionary works offline on your server: nothing you look up leaves it.

Lookups work in books (EPUB, MOBI, AZW3). They are not available in comics, manga or PDFs.

## Looking up a word

| Where | How |
| --- | --- |
| Computer (mouse) | Double-click the word |
| Phone or tablet (touch, pen) | Press and hold the word for about half a second |

1. Double-click or press and hold a word. The word is highlighted.
2. A card opens above or below the word. On a narrow screen, up to 600 px wide, it opens as a sheet from the bottom.
3. Read the meaning. Close the card with a tap outside it, with `Esc`, or by dragging the sheet down. It also closes when the page turns.

A single tap or click keeps its usual meaning (turn the page, show the bars, follow a link). With a mouse, a click on a word near the page edge waits a moment for a possible second click, so a double-click does not turn two pages.

### What the card shows

- The word, its kind (noun, verb and so on) and the numbered meanings. The first three are shown; **N more meanings** shows the rest and **Show fewer** folds them again.
- A note if the word is an inflected form ("Form of …") or a compound ("Compound: …"), so you find the base word.
- A **Translation** section when the book is in a different language than the app, for English and German (see below).
- The source: the entry on Wiktionary, with a link and its licence.

If there is no entry, the card says "No entry found for …".

## Which languages

The dictionary is built from Wiktionary and available for **German** and **English**. Which one is used depends on the **language of the book**. If the book does not say, the language of the app is used.

An admin has to install a dictionary once per language, under **Dictionaries**. If it is missing, the card says "The German dictionary is not installed." and tells you to ask an administrator. For a language without a dictionary you get "There is no dictionary for … yet."

### Translations

If the book is in English and the app is set to German, or the other way round, the card also shows the translation of the word into the language of the app. The German dictionary provides English to German, the English one German to English. Your language is set under [My account](account.md#language).

## Word hints

Word hints put a short explanation in small type above rare words, without you having to tap. They are useful when you read in a language that is not your first one.

1. Open **Display settings** and, if needed, choose **Applies to**, see [Reader settings](reader-settings.md#where-a-setting-applies).
2. Turn on **Word hints**.
3. Set the **Hint level** from 1 to 5. The level is about difficulty: level 1 explains only the hardest words, each higher level adds easier ones. For words that have no rating, how rare the word is decides. The slider reads **Few** to **Many**.

The default is off, with level 2. The hints are always in the language of the book, not translated.

The switch is greyed out while the dictionary of the book's language is not installed, or was installed before hints existed. The setting then says what is missing: "Needs the German dictionary. An administrator can install it under Dictionaries." or "An administrator needs to reinstall it." After an update of Tsundoku, dictionaries that need it are reinstalled automatically in the background, and keep working meanwhile; an administrator can turn this off under **Dictionaries**.

## More

How lookups and hints work in depth, and where the data comes from, is in the [dictionary reference](../dictionary.md).
