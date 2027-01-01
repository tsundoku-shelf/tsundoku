// Saves one book for offline reading: fetches everything the reader needs and stores the responses in
// the offline cache (served later by the service worker, see sw.ts), then adds it to the index.
import { ApiError } from '../api/client'
import type { Book } from '../api/books'
import { engineFor } from '../reader/settings'
import { deleteBookEntries, deleteNarrationEntries, openOfflineCache } from './cache'
import { idb, type OfflineBook } from './idb'
import { fetchIndex, saveNarration, type NarrationIndex } from './narration'
import { bookUrl, fileUrl, marker, marksUrl, pagesUrl, pageUrl, progressUrl, settingsUrl, thumbUrl } from './shared'

/** Why a download stopped. `cancelled` is not an error. */
export type DownloadFailure = 'quota' | 'unsupported' | 'network' | 'cancelled' | 'failed'

export class DownloadError extends Error {
  reason: DownloadFailure
  constructor(reason: DownloadFailure) {
    super(reason)
    this.reason = reason
  }
}

const PAGE_PARALLEL = 3

async function get(url: string, signal: AbortSignal): Promise<Response> {
  // Revalidated: files and pages are browser-cached, and a download must not keep a changed file's old copy.
  const res = await fetch(url, { credentials: 'same-origin', cache: 'no-cache', signal })
  if (!res.ok) throw new ApiError(res.status, `HTTP ${res.status}`)
  return res
}

const narrationRecord = (i: NarrationIndex) => ({ version: i.version, voice: i.voice, voiceName: i.voice_name, langs: i.langs, bytes: i.bytes })
/** For the narration: it asks for ranges and judges the answers itself. */
const plainFetch = (url: string, init: RequestInit) => fetch(url, init)

/**
 * Downloads a book, with `narration` also its finished narration if there is one. `onProgress` gets a
 * fraction between 0 and 1. On any failure (and on cancel) everything stored for the book so far is
 * removed again.
 */
export async function downloadBook(bookId: number, userId: number, signal: AbortSignal, onProgress: (fraction: number) => void, narration = false): Promise<OfflineBook> {
  try {
    return await run(bookId, userId, signal, onProgress, narration)
  } catch (e) {
    await deleteBookEntries(bookId).catch(() => {})
    await idb.del('books', bookId).catch(() => {})
    throw classify(e, signal)
  }
}

/**
 * Saves the narration of a book that is on the device, in place of an older one. A failure or a cancel
 * removes the audio only.
 */
export async function downloadNarration(bookId: number, signal: AbortSignal, onProgress: (fraction: number) => void): Promise<void> {
  const setNarration = (narration: OfflineBook['narration']) => idb.update<OfflineBook>('books', bookId, (b) => b && { ...b, narration })
  try {
    const index = await fetchIndex(bookId, plainFetch, signal)
    if (!index) throw new DownloadError('failed')
    // Forgotten first, so that nobody reads old places in new audio.
    await setNarration(undefined)
    await deleteNarrationEntries(bookId)
    void navigator.storage?.persist?.().catch(() => {})
    await saveNarration(bookId, index, { fetch: plainFetch, cache: await openOfflineCache() }, signal, (n) => onProgress(n / index.bytes))
    await setNarration(narrationRecord(index))
    // The book may have been removed meanwhile.
    if (!(await idb.get('books', bookId))) await deleteNarrationEntries(bookId)
  } catch (e) {
    // Without a new index the old copy is still whole.
    const kept = (await idb.get<OfflineBook>('books', bookId).catch(() => undefined))?.narration
    if (!kept) await deleteNarrationEntries(bookId).catch(() => {})
    throw classify(e, signal)
  }
}

function classify(e: unknown, signal: AbortSignal): DownloadError {
  if (e instanceof DownloadError) return e
  if (signal.aborted || (e instanceof DOMException && e.name === 'AbortError')) return new DownloadError('cancelled')
  if (e instanceof DOMException && e.name === 'QuotaExceededError') return new DownloadError('quota')
  if (e instanceof TypeError) return new DownloadError('network')
  return new DownloadError('failed')
}

async function run(bookId: number, userId: number, signal: AbortSignal, report: (fraction: number) => void, narration: boolean): Promise<OfflineBook> {
  const cache = await openOfflineCache()
  // Start clean: a repeated download replaces the old copy.
  await deleteBookEntries(bookId)
  void navigator.storage?.persist?.().catch(() => {})
  let bytes = 0

  /** Fetches a small response, stores it and returns its text. */
  const keep = async (url: string): Promise<string> => {
    const res = await get(url, signal)
    const text = await res.text()
    bytes += text.length
    await cache.put(url, new Response(text, { headers: { 'Content-Type': res.headers.get('Content-Type') ?? 'application/json' } }))
    return text
  }

  const book = JSON.parse(await keep(bookUrl(bookId))) as Book
  const index = narration ? await fetchIndex(bookId, plainFetch, signal) : null
  // The progress is shared between book and audio by their bytes.
  const share = index ? (book.size_bytes ?? 0) / ((book.size_bytes ?? 0) + index.bytes) : 1
  const onProgress = (fraction: number) => report(fraction * share)
  const engine = engineFor(book.format)
  if (engine === 'unsupported') throw new DownloadError('unsupported')
  await keep(settingsUrl(bookId))
  const progress = JSON.parse(await keep(progressUrl(bookId))) as { completed?: boolean } | null
  await keep(marksUrl(bookId))
  if (book.cover_url) {
    try {
      const res = await get(book.cover_url, signal)
      const buf = await res.arrayBuffer()
      bytes += buf.byteLength
      // Stored without the version query, so a re-download replaces the cover instead of adding a second one (the service worker ignores the query).
      await cache.put(book.cover_url.split('?')[0], new Response(buf, { headers: { 'Content-Type': res.headers.get('Content-Type') ?? 'image/jpeg' } }))
    } catch (e) {
      if (e instanceof DOMException || !(e instanceof ApiError)) throw e // a book without a cover is fine
    }
  }
  onProgress(0.02)

  if (engine === 'comic') {
    const list = JSON.parse(await keep(pagesUrl(bookId))) as { pages: { n: number }[] }
    const urls = list.pages.flatMap((p) => [pageUrl(bookId, p.n), thumbUrl(bookId, p.n)])
    let done = 0
    let next = 0
    const worker = async () => {
      while (next < urls.length) {
        const url = urls[next++]
        const res = await get(url, signal)
        const buf = await res.arrayBuffer()
        bytes += buf.byteLength
        await cache.put(url, new Response(buf, { headers: { 'Content-Type': res.headers.get('Content-Type') ?? 'image/jpeg' } }))
        onProgress(0.02 + (0.98 * ++done) / urls.length)
      }
    }
    await Promise.all(Array.from({ length: PAGE_PARALLEL }, worker))
  } else {
    if (engine === 'pdf') {
      const { prefetchPdfjs } = await import('../reader/pdf/pdfjs')
      await prefetchPdfjs().catch(() => {}) // the reader still loads it when online
    }
    const url = fileUrl(bookId)
    const res = await get(url, signal)
    const total = Number(res.headers.get('Content-Length')) || book.size_bytes || 0
    // The copy goes into the cache while the other half of the stream is counted for the progress.
    const stored = cache.put(url, res.clone())
    const reader = res.body?.getReader()
    let got = 0
    if (reader) {
      for (;;) {
        const { done, value } = await reader.read()
        if (done) break
        got += value.byteLength
        if (total > 0) onProgress(0.02 + 0.98 * Math.min(1, got / total))
      }
    }
    await stored
    bytes += got
  }

  if (index) await saveNarration(bookId, index, { fetch: plainFetch, cache }, signal, (n) => report(share + (1 - share) * (n / index.bytes)))

  const record: OfflineBook = {
    bookId,
    userId,
    title: book.title,
    series: book.series_title,
    number: book.number,
    ...(book.series_id != null && { seriesId: book.series_id }),
    cover: book.cover_url,
    format: book.format,
    engine,
    bytes,
    downloadedAt: new Date().toISOString(),
    marker: marker(book),
    // Saved although read already: "remove read books" leaves it until it is finished again.
    ...(progress?.completed === true && { keepRead: true }),
    ...(index && { narration: narrationRecord(index) }),
  }
  await idb.put('books', record)
  report(1)
  return record
}
