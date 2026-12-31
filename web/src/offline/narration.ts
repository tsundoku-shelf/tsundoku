// The saved narration of a book: its index under narration/index and the audio in parts of a few
// megabytes, cut between sentences, under narration/audio?part=N. No DOM and no globals in here: the
// cache and fetch are handed in.
import { narrationAudioUrl, narrationIndexUrl } from './shared.ts'

/** The answer of GET /books/{id}/narration/index. */
export type NarrationIndex = {
  version: string
  voice: string
  voice_name: string
  langs: string[]
  bytes: number
  /** Key, offset and length of each text (passage, or sentence in older ones), in the order of the file. */
  sentences: [string, number, number][]
}

export type StoredIndex = NarrationIndex & {
  /** Where each part begins in the file. */
  parts: number[]
}

export const PART_SIZE = 8 * 1024 * 1024
/** Says which version a stored part belongs to. */
export const VERSION_HEADER = 'X-Narration-Version'

export const partUrl = (bookId: number, n: number) => `${narrationAudioUrl(bookId)}?part=${n}`

/** The starts of the parts: a new one begins with the sentence that would make the last one too big. */
export function planParts(sentences: NarrationIndex['sentences'], size = PART_SIZE): number[] {
  const parts = [0]
  for (const [, offset, length] of sentences) {
    const start = parts[parts.length - 1]
    if (offset > start && offset + length - start > size) parts.push(offset)
  }
  return parts
}

/** The part that holds the byte at `offset`. */
export function partOf(parts: number[], offset: number): number {
  let lo = 0
  let hi = parts.length - 1
  while (lo < hi) {
    const mid = (lo + hi + 1) >> 1
    if (parts[mid] <= offset) lo = mid
    else hi = mid - 1
  }
  return lo
}

export type NarrationStore = {
  fetch: (url: string, init: RequestInit) => Promise<Response>
  cache: Pick<Cache, 'put'>
}

/** The index of a finished narration; null if there is none. */
export async function fetchIndex(bookId: number, get: NarrationStore['fetch'], signal: AbortSignal): Promise<NarrationIndex | null> {
  const res = await get(narrationIndexUrl(bookId), { credentials: 'same-origin', cache: 'no-store', signal })
  if (res.status === 404) return null
  if (!res.ok) throw new Error(`HTTP ${res.status}`)
  return (await res.json()) as NarrationIndex
}

/**
 * Saves the audio of `index` part by part, and the index last: with it the copy is complete.
 * `onBytes` gets the number of bytes saved so far.
 */
export async function saveNarration(bookId: number, index: NarrationIndex, store: NarrationStore, signal: AbortSignal, onBytes: (n: number) => void): Promise<void> {
  const parts = planParts(index.sentences)
  const etag = `"${index.version}"`
  for (let n = 0; n < parts.length; n++) {
    const start = parts[n]
    const end = parts[n + 1] ?? index.bytes
    const res = await store.fetch(narrationAudioUrl(bookId), { credentials: 'same-origin', cache: 'no-store', headers: { Range: `bytes=${start}-${end - 1}`, 'If-Range': etag }, signal })
    // Anything but the asked range of the same version must not be mixed with the other parts.
    if (res.status !== 206 || res.headers.get('ETag')?.replace(/^W\//, '') !== etag) {
      void res.body?.cancel().catch(() => {})
      throw new Error(`narration part ${n}: HTTP ${res.status}`)
    }
    const audio = await res.arrayBuffer()
    if (audio.byteLength !== end - start) throw new Error(`narration part ${n}: wrong length`)
    signal.throwIfAborted()
    await store.cache.put(partUrl(bookId, n), new Response(audio, { headers: { 'Content-Type': 'audio/mpeg', [VERSION_HEADER]: index.version } }))
    onBytes(end)
  }
  signal.throwIfAborted()
  const stored: StoredIndex = { ...index, parts }
  await store.cache.put(narrationIndexUrl(bookId), new Response(JSON.stringify(stored), { headers: { 'Content-Type': 'application/json' } }))
}
