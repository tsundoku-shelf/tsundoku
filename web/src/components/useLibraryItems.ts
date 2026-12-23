import { keepPreviousData } from '@tanstack/react-query'
import { api, type Paged } from '../api/client'
import type { LibraryItem } from './shelf/entries'
import { DEFAULT_SORT, type LibraryOrder, type LibrarySortField } from './useLibrarySort'

/** Everything a library shows on its shelves, in one go: series and standalone volumes mixed and sorted
 * (by title unless `sort` says otherwise; the server does the sorting, leading articles aside). The server sends lean
 * rows (no summaries, covers as URLs); the shelves are virtualised, so the size of the list costs next to nothing.
 * The sort is part of the key, below the prefix `['library', id, 'all']` that invalidations use; the previous order
 * stays on screen while the new one loads. */
export function libraryItemsQuery(id: number, sort: LibrarySortField = DEFAULT_SORT.sort, order: LibraryOrder = DEFAULT_SORT.order) {
  return {
    queryKey: ['library', id, 'all', sort, order] as const,
    queryFn: async (): Promise<LibraryItem[]> => (await api<Paged<LibraryItem>>('GET', `/libraries/${id}/items?sort=${sort}&order=${order}`)).items,
    placeholderData: keepPreviousData,
  }
}
