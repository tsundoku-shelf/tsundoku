import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useCallback } from 'react'
import { api } from '../api/client'

export const SORT_FIELDS = ['title', 'author', 'added', 'read', 'year'] as const
/** Boards can also keep the user's own order. */
export const BOARD_SORT_FIELDS = ['own', ...SORT_FIELDS] as const
export type LibrarySortField = (typeof BOARD_SORT_FIELDS)[number]
export type LibraryOrder = 'asc' | 'desc'
export type LibrarySort = { sort: LibrarySortField; order: LibraryOrder }
/** A library id, 'all' for the overview page (it applies to every row) or 'boards'. */
export type SortScope = number | 'all' | 'boards'

export const DEFAULT_SORT: LibrarySort = { sort: 'title', order: 'asc' }

/** The direction a field starts with: names ascending, dates and years newest first. */
export function defaultOrder(sort: LibrarySortField): LibraryOrder {
  return sort === 'own' || sort === 'title' || sort === 'author' ? 'asc' : 'desc'
}

type Saved = Record<string, { sort: string; order: string; hide_read?: boolean }>

const KEY = ['library-sort'] as const


/** The saved shelf order of this scope and its "hide read books" switch (per user, kept on the server) with setters that
 * update them at once and save them.
 * `ready` turns true when the saved choices have arrived (or failed to), so a page can wait with its first request
 * and not load the shelves twice. */
export function useLibrarySort(scope: SortScope) {
  const qc = useQueryClient()
  const key = String(scope)
  const saved = useQuery({ queryKey: KEY, queryFn: () => api<Saved>('GET', '/library-sort'), staleTime: 60_000 })
  const mine = saved.data?.[key]
  const fields: readonly string[] = scope === 'boards' ? BOARD_SORT_FIELDS : SORT_FIELDS
  const current: LibrarySort =
    mine && fields.includes(mine.sort)
      ? { sort: mine.sort as LibrarySortField, order: mine.order === 'desc' ? 'desc' : 'asc' }
      : scope === 'boards'
        ? { sort: 'own', order: 'asc' }
        : DEFAULT_SORT

  const save = useMutation({
    mutationFn: (next: Saved[string]) => api('PUT', `/library-sort/${key}`, next),
    onMutate: async (next) => {
      await qc.cancelQueries({ queryKey: KEY })
      const before = qc.getQueryData<Saved>(KEY)
      qc.setQueryData<Saved>(KEY, { ...before, [key]: next })
      return { before }
    },
    onError: (_e, _next, ctx) => qc.setQueryData(KEY, ctx?.before),
    onSettled: () => void qc.invalidateQueries({ queryKey: KEY }),
  })
  const mutate = save.mutate
  // Unknown (the saved choices did not load) is left out, so the server keeps its value.
  const saveHideRead = mine?.hide_read
  /** Picks a field (its default direction follows) or, with `order`, only the direction. */
  const set = useCallback((sort: LibrarySortField, order: LibraryOrder = defaultOrder(sort)) => mutate({ sort, order, hide_read: saveHideRead }), [mutate, saveHideRead])
  const { sort, order } = current
  const setHideRead = useCallback((hide: boolean) => mutate({ sort, order, hide_read: hide }), [mutate, sort, order])

  return { sort, order, hideRead: !!saveHideRead, ready: !saved.isPending, set, setHideRead }
}
