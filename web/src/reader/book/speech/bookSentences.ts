// Every passage of a book, without a page: what a narration is made of. The texts are those the
// reader has the server's voices speak (see bookText.ts and sentences.ts).
import { adjacentSection, bookLanguage, declaresLanguage, parseSection, type SpokenBook } from './bookText.ts'
import { sentencesOf } from './sentences.ts'

export type BookSentence = { lang: string; text: string }
export type BookText = {
  /** The book's language, two letters. */
  lang: string
  /** The passages: each (language, text) once, in the order of its first occurrence. */
  sentences: BookSentence[]
}

const primary = (lang: string) => lang.split(/[-_]/)[0].toLowerCase()

export async function sentencesOfBook(book: SpokenBook, signal?: AbortSignal): Promise<BookText> {
  const language = bookLanguage(book)
  const seen = new Set<string>()
  const sentences: BookSentence[] = []
  for (let i = adjacentSection(book.sections, -1, 1); i !== null; i = adjacentSection(book.sections, i, 1)) {
    // The page stays usable while a big book is read.
    await new Promise((r) => setTimeout(r, 0))
    signal?.throwIfAborted()
    for (const { lang, passage } of sentencesOf(await parseSection(book, i), language, declaresLanguage(book))) {
      const { text } = passage
      const key = `${primary(lang)}\n${text}`
      if (seen.has(key)) continue
      seen.add(key)
      sentences.push({ lang, text })
    }
  }
  signal?.throwIfAborted()
  return { lang: primary(language.trim()), sentences }
}
