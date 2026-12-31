// Loads the file of a book and collects its sentences.
import { fileUrl } from '../../../offline/shared'
import { loadFoliate } from '../foliate'
import { sentencesOfBook, type BookText } from './bookSentences'

export async function readBookSentences(bookId: number, signal: AbortSignal): Promise<BookText> {
  const res = await fetch(fileUrl(bookId), { credentials: 'same-origin', cache: 'no-cache', signal })
  if (!res.ok) throw new Error(`HTTP ${res.status}`)
  const file = new File([await res.blob()], `book-${bookId}`)
  const foliate = await loadFoliate()
  signal.throwIfAborted()
  return sentencesOfBook(await foliate.openBook(file), signal)
}
