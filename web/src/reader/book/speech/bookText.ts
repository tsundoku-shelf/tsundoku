// Which sections are read aloud, in which language and from which document. Shared by the reader
// (controller.ts) and by the narration of a whole book (bookSentences.ts): their texts have to match.
/** What is needed of a book opened by foliate-js (see foliate.ts). */
export type SpokenBook = {
  sections: { id: string; linear?: string; load: () => Promise<string>; createDocument: () => Promise<Document> }[]
  metadata?: { language?: string | string[] }
  loadBlob?: (path: string) => Promise<Blob | null> | Blob | null
}

const declared = (book: SpokenBook) => {
  const l = book.metadata?.language
  return Array.isArray(l) ? l[0] : l
}

/** The book's language as a full tag, for documents that do not name their own. */
export const bookLanguage = (book: SpokenBook) => declared(book) || navigator.language

/** False: `bookLanguage` is a guess. */
export const declaresLanguage = (book: SpokenBook) => !!declared(book)

/** A document without a `lang` attribute on its root gets that of the book, shown or not. */
export function declareLanguage(doc: Document, book: SpokenBook) {
  if (doc.documentElement) doc.documentElement.lang ||= declared(book) ?? ''
}

/** The section before or after that is part of the reading order, null at the end of the book. */
export function adjacentSection(sections: SpokenBook['sections'], index: number, dir: 1 | -1) {
  for (let i = index + dir; i >= 0 && i < sections.length; i += dir) if (sections[i]?.linear !== 'no') return i
  return null
}

/** The document of a section that is not on screen. */
export async function parseSection(book: SpokenBook, index: number): Promise<Document> {
  const section = book.sections[index]
  let doc = await section.createDocument()
  if (doc.querySelector('parsererror')) {
    // Broken XHTML is shown as HTML (see sanitize.ts); read it the same way.
    const file = await book.loadBlob?.(section.id)
    if (file) doc = new DOMParser().parseFromString(await file.text(), 'text/html')
    else if (!book.loadBlob) {
      // MOBI/AZW3: loading the section switches the parser to HTML.
      await section.load()
      doc = await section.createDocument()
    }
  }
  declareLanguage(doc, book)
  return doc
}
