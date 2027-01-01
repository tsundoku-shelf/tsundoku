// One-tap read/unread from the shelves, the list and the series header: optimistic, one request after the other, with
// a message that offers the undo (ReadToast, mounted in Layout). The message lives outside the pages, so it stays
// while moving around in the app.
import { useQueryClient, type QueryClient } from '@tanstack/react-query'
import type { TFunction } from 'i18next'
import { useCallback, useSyncExternalStore } from 'react'
import { getProgressState, markRead, markSeriesRead, restoreProgress, type ProgressState } from '../api/books'
import { duringMark } from '../offline/removeRead'
import { applyRead, cancelReads, refresh } from './readState'

export type QuickTarget = { kind: 'book'; id: number; seriesId: number | null; title: string } | { kind: 'series'; id: number; title: string }

export type QuickToggle = (target: QuickTarget, read: boolean) => void

/** What a toggle button needs: the state, its name and, if it says more, its tooltip. */
export type ReadToggleProps = { read: boolean; label: string; hint?: string; onToggle: () => void }

/** `count` adds "3 of 12 read" to the tooltip of a partly read series. */
export function toggleProps(t: TFunction, target: QuickTarget, read: boolean, onToggle: QuickToggle, count?: { read: number; total: number }): ReadToggleProps {
  const { title } = target
  const key = target.kind === 'series' ? (read ? 'quickRead.markSeriesUnread' : 'quickRead.markSeries') : read ? 'quickRead.markBookUnread' : 'quickRead.markBook'
  const label = t(key, { title })
  const partly = count && count.read > 0 && count.read < count.total
  return { read, label, hint: partly ? t('quickRead.partly', { label, read: count.read, total: count.total }) : undefined, onToggle: () => onToggle(target, !read) }
}

export type ReadMessage = {
  id: number
  kind: 'book' | 'series'
  title: string
  read: boolean
  /** Volumes changed. */
  count: number
  /** The states to restore. */
  previous: ProgressState[]
  failed?: 'mark' | 'undo'
  busy?: boolean
}

let message: ReadMessage | null = null
let lastId = 0
const listeners = new Set<() => void>()
function show(m: ReadMessage | null) {
  message = m
  listeners.forEach((fn) => fn())
}
const subscribe = (fn: () => void) => {
  listeners.add(fn)
  return () => void listeners.delete(fn)
}

export const useReadMessage = () => useSyncExternalStore(subscribe, () => message)
export const dismissReadMessage = () => show(null)

// Requests go one after the other (the state before a toggle must be read after the one before it), and the caches are
// refetched only after the last one, so an older answer cannot undo a newer optimistic state.
let chain: Promise<unknown> = Promise.resolve()
let pending = 0
function enqueue(qc: QueryClient, task: () => Promise<void>) {
  pending++
  chain = chain.then(task).finally(() => {
    if (--pending === 0) refresh(qc)
  })
}

function quickRead(qc: QueryClient, target: QuickTarget, read: boolean) {
  const applied = cancelReads(qc).then(() =>
    target.kind === 'book' ? applyRead(qc, new Set([target.id]), target.seriesId, read) : applyRead(qc, null, target.id, read),
  )
  enqueue(qc, async () => {
    const revert = await applied
    const base = { id: ++lastId, kind: target.kind, title: target.title, read }
    try {
      const previous = await duringMark(
        async (): Promise<ProgressState[]> => {
          if (target.kind === 'series') return (await markSeriesRead(target.id, read)).previous
          const before = await getProgressState(target.id)
          await markRead(target.id, read)
          return [before]
        },
        (states) => {
          // A volume that was read already did not change.
          const ids = states.filter((p) => !read || !(p.completed && p.percent >= 1)).map((p) => p.book_id)
          return read ? { read: ids } : { unread: ids }
        },
      )
      // Nothing changed (someone else was faster): nothing to report.
      if (previous.length > 0) show({ ...base, count: previous.length, previous })
    } catch {
      revert()
      show({ ...base, count: 0, previous: [], failed: 'mark' })
    }
  })
}

export function useQuickRead(): QuickToggle {
  const qc = useQueryClient()
  return useCallback((target: QuickTarget, read: boolean) => quickRead(qc, target, read), [qc])
}

export function useUndoRead() {
  const qc = useQueryClient()
  return useCallback(
    (m: ReadMessage) => {
      show({ ...m, busy: true, failed: undefined })
      enqueue(qc, async () => {
        try {
          // Undoing "unread" marks books as read again.
          await duringMark(
            () => restoreProgress(m.previous),
            () => ({
              read: m.previous.filter((p) => p.completed).map((p) => p.book_id),
              unread: m.previous.filter((p) => !p.completed).map((p) => p.book_id),
            }),
          )
          if (message?.id === m.id) show(null)
        } catch {
          if (message?.id === m.id) show({ ...m, busy: false, failed: 'undo' })
        }
      })
    },
    [qc],
  )
}
