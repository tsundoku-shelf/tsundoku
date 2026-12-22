// Keeps a few page images referenced and decoded ahead of the reader.
const cache = new Map<string, HTMLImageElement>()
const MAX = 24

// Page images are browser-cached for a day: the version of the page list, which changes with the
// file, is part of their address. Set when the list arrives, before anything draws a page.
const versions = new Map<number, string>()
export const setPageVersion = (bookId: number, version: string | undefined) => void versions.set(bookId, version ?? '')
const versioned = (bookId: number) => (versions.get(bookId) ? `?v=${encodeURIComponent(versions.get(bookId)!)}` : '')

export const pageUrl = (bookId: number, n: number) => `/api/v1/books/${bookId}/pages/${n}${versioned(bookId)}`
export const thumbUrl = (bookId: number, n: number) => `/api/v1/books/${bookId}/pages/${n}/thumb${versioned(bookId)}`

export function preload(url: string) {
  const hit = cache.get(url)
  if (hit) {
    cache.delete(url)
    cache.set(url, hit) // most recently used last
    return
  }
  const img = new Image()
  img.decoding = 'async'
  img.src = url
  img.decode().catch(() => {})
  cache.set(url, img)
  if (cache.size > MAX) cache.delete(cache.keys().next().value!)
}
