import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useCallback } from 'react'
import { api } from '../api/client'

export const SORT_FIELDS = ['title', 'author', 'added', 'read', 'year'] as const
export type LibrarySortField = (typeof SORT_FIELDS)[number]
export type LibraryOrder = 'asc' | 'desc'
export type LibrarySort = { sort: LibrarySortField; order: LibraryOrder }
/** A library id, or 'all' for the overview page (it applies to every row). */
export type SortScope = number | 'all'

export const DEFAULT_SORT: LibrarySort = { sort: 'title', order: 'asc' }

/** The direction a field starts with: names ascending, dates and years newest first. */
export function defaultOrder(sort: LibrarySortField): LibraryOrder {
  return sort === 'title' || sort === 'author' ? 'asc' : 'desc'
}

type Saved = Record<string, { sort: string; order: string }>

const KEY = ['library-sort'] as const

const isField = (s: string): s is LibrarySortField => (SORT_FIELDS as readonly string[]).includes(s)

/** The saved shelf order of this scope (per user, kept on the server) and a setter that updates it at once and saves it.
 * `ready` turns true when the saved choices have arrived (or failed to), so a page can wait with its first request
 * and not load the shelves twice. */
export function useLibrarySort(scope: SortScope) {
  const qc = useQueryClient()
  const key = String(scope)
  const saved = useQuery({ queryKey: KEY, queryFn: () => api<Saved>('GET', '/library-sort'), staleTime: 60_000 })
  const mine = saved.data?.[key]
  const current: LibrarySort = mine && isField(mine.sort) ? { sort: mine.sort, order: mine.order === 'desc' ? 'desc' : 'asc' } : DEFAULT_SORT

  const save = useMutation({
    mutationFn: (next: LibrarySort) => api('PUT', `/library-sort/${key}`, next),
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
  /** Picks a field (its default direction follows) or, with `order`, only the direction. */
  const set = useCallback((sort: LibrarySortField, order: LibraryOrder = defaultOrder(sort)) => mutate({ sort, order }), [mutate])

  return { ...current, ready: !saved.isPending, set }
}
