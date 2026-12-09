import { api, type Book, type Paged, type Series } from '../api'
import type { LibraryItem } from './shelf/entries'

/** Everything a library shows on its shelves, in one go: all series, then all standalone volumes. The server sends
 * lean rows (no summaries, covers as URLs); the shelves are virtualised, so the size of the list costs next to nothing. */
export function libraryItemsQuery(id: number) {
  return {
    queryKey: ['library', id, 'all'] as const,
    queryFn: async (): Promise<LibraryItem[]> => {
      const [series, books] = await Promise.all([
        api<Paged<Series>>('GET', `/libraries/${id}/series?limit=all`),
        api<Paged<Book>>('GET', `/libraries/${id}/books?standalone=1&limit=all`),
      ])
      return [...series.items.map((series): LibraryItem => ({ type: 'series', series })), ...books.items.map((book): LibraryItem => ({ type: 'book', book }))]
    },
  }
}
