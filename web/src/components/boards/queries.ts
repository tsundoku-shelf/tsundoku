import { keepPreviousData, useMutation, useQueryClient, type QueryClient } from '@tanstack/react-query'
import { api, ApiError, type Paged } from '../../api/client'
import type { TFunction } from 'i18next'
import { errorText } from '../../lib/errors'
import type { LibraryItem } from '../shelf/entries'
import type { LibraryOrder, LibrarySortField } from '../useLibrarySort'
import { refKey, refOf, type BoardRef } from './logic'

export type Board = { id: number; name: string; item_count: number; /** Only when asked for an item. */ contains?: boolean }

export const NAME_MAX = 60

// All keys start with 'library': whatever refetches the shelf lists (reading, scans, edits, deletes) refetches the
// boards too. The items have 'all' in third place like the library shelves, so applyRead writes into them (readState.ts).
const BOARDS = ['library', 'boards'] as const
const LISTS = [...BOARDS, 'list'] as const
const itemsKey = (id: number) => [...BOARDS, 'all', id] as const

/** The boards in their order; with `item`, each says whether it holds it. */
export function boardsQuery(item?: BoardRef) {
  return {
    queryKey: item ? ([...LISTS, item.type, item.id] as const) : LISTS,
    queryFn: () => api<Board[]>('GET', item ? `/boards?${item.type}=${item.id}` : '/boards'),
  }
}

export function boardItemsQuery(id: number, sort: LibrarySortField, order: LibraryOrder) {
  return {
    queryKey: [...itemsKey(id), sort, order] as const,
    queryFn: async (): Promise<LibraryItem[]> => (await api<Paged<LibraryItem>>('GET', `/boards/${id}/items?sort=${sort}&order=${order}`)).items,
    placeholderData: keepPreviousData,
  }
}

/** A failed change of a board in words. The server answers 409 for a taken name and 400 at its limits. */
export function boardError(t: TFunction, err: unknown, limit: 'boards' | 'items'): string {
  if (err instanceof ApiError && err.status === 409) return t('boards.duplicate')
  if (err instanceof ApiError && err.status === 400) return t(limit === 'boards' ? 'boards.limitBoards' : 'boards.limitItems')
  return errorText(t, err)
}

function patchLists(qc: QueryClient, change: (boards: Board[], key: readonly unknown[]) => Board[]) {
  for (const [key, data] of qc.getQueriesData<Board[]>({ queryKey: LISTS })) {
    if (data) qc.setQueryData<Board[]>(key, change(data, key))
  }
}

const refresh = (qc: QueryClient) => qc.invalidateQueries({ queryKey: BOARDS })

export function useCreateBoard() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ name, item }: { name: string; item?: BoardRef }) => api<Board>('POST', '/boards', { name, ...(item ? { [`${item.type}_id`]: item.id } : {}) }),
    onSuccess: () => refresh(qc),
  })
}

export function useRenameBoard() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, name }: { id: number; name: string }) => api<Board>('PATCH', `/boards/${id}`, { name }),
    onSuccess: (_b, { id, name }) => {
      patchLists(qc, (boards) => boards.map((b) => (b.id === id ? { ...b, name } : b)))
      return refresh(qc)
    },
  })
}

export function useDeleteBoard() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: number) => api('DELETE', `/boards/${id}`),
    onSuccess: (_r, id) => {
      patchLists(qc, (boards) => boards.filter((b) => b.id !== id))
      qc.removeQueries({ queryKey: itemsKey(id) })
      return refresh(qc)
    },
  })
}

export function useOrderBoards() {
  const qc = useQueryClient()
  return useMutation({
    scope: { id: 'boards' },
    mutationFn: (ids: number[]) => api('PUT', '/boards/order', { ids }),
    onMutate: async (ids) => {
      await qc.cancelQueries({ queryKey: LISTS })
      patchLists(qc, (boards) => [...boards].sort((a, b) => ids.indexOf(a.id) - ids.indexOf(b.id)))
    },
    onSettled: () => refresh(qc),
  })
}

/** Writes "the board holds the item, or no longer" into the cached board lists. */
function patchMember(qc: QueryClient, boardId: number, item: BoardRef, on: boolean) {
  patchLists(qc, (boards, key) =>
    boards.map((b) => {
      if (b.id !== boardId) return b
      const mine = key[3] === item.type && key[4] === item.id
      return { ...b, item_count: Math.max(0, b.item_count + (on ? 1 : -1)), ...(mine ? { contains: on } : {}) }
    }),
  )
}

/** Puts an item on a board or takes it off: at once on screen, taken back if the server refuses. */
export function useSetMember() {
  const qc = useQueryClient()
  return useMutation({
    mutationKey: ['board-member'],
    // One after the other, so quick clicks arrive in their order.
    scope: { id: 'boards' },
    mutationFn: ({ boardId, item, on }: { boardId: number; item: BoardRef; on: boolean }) =>
      on ? api('PUT', `/boards/${boardId}/items`, { [`${item.type}_id`]: item.id }) : api('DELETE', `/boards/${boardId}/items/${item.type}/${item.id}`),
    onMutate: async ({ boardId, item, on }) => {
      await qc.cancelQueries({ queryKey: BOARDS })
      patchMember(qc, boardId, item, on)
      if (!on) qc.setQueriesData<LibraryItem[]>({ queryKey: itemsKey(boardId) }, (items) => items?.filter((it) => refKey(refOf(it)) !== refKey(item)))
    },
    onError: (_e, { boardId, item, on }) => patchMember(qc, boardId, item, !on),
    onSettled: () => {
      if (qc.isMutating({ mutationKey: ['board-member'] }) <= 1) return refresh(qc)
    },
  })
}

export function useOrderItems(boardId: number) {
  const qc = useQueryClient()
  return useMutation({
    scope: { id: 'boards' },
    mutationFn: (items: BoardRef[]) => api('PUT', `/boards/${boardId}/items/order`, { items }),
    onMutate: async (refs) => {
      await qc.cancelQueries({ queryKey: itemsKey(boardId) })
      const at = new Map(refs.map((r, i) => [refKey(r), i]))
      qc.setQueryData<LibraryItem[]>(boardItemsQuery(boardId, 'own', 'asc').queryKey, (items) => items && [...items].sort((a, b) => (at.get(refKey(refOf(a))) ?? 0) - (at.get(refKey(refOf(b))) ?? 0)))
    },
    onSettled: () => refresh(qc),
  })
}
