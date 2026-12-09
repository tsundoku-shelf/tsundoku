import { api, type Paged } from '../api'
import type { LibraryItem } from './shelf/entries'

/** Everything a library shows on its shelves, in one go: series and standalone volumes mixed and sorted by title
 * (the server does the sorting, leading articles aside). The server sends lean rows (no summaries, covers as URLs);
 * the shelves are virtualised, so the size of the list costs next to nothing. */
export function libraryItemsQuery(id: number) {
  return {
    queryKey: ['library', id, 'all'] as const,
    queryFn: async (): Promise<LibraryItem[]> => (await api<Paged<LibraryItem>>('GET', `/libraries/${id}/items`)).items,
  }
}
