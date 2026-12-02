// Keeps a few page images referenced and decoded ahead of the reader.
const cache = new Map<string, HTMLImageElement>()
const MAX = 24

export const pageUrl = (bookId: number, n: number) => `/api/v1/books/${bookId}/pages/${n}`
export const thumbUrl = (bookId: number, n: number) => `/api/v1/books/${bookId}/pages/${n}/thumb`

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
