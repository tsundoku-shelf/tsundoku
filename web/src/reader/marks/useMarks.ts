// Bookmarks and notes of the current user in one book. Changes show at once (optimistic) and are
// sent in the background; offline ones are queued (offline/marksQueue.ts) and sent later. The list is
// the server's, with the queued changes and those of this visit applied on top (merge.ts).
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { api } from '../../api/client'
import { sqlTime, storeCachedMarks } from '../../offline/cache'
import { flushMarks, opTime, queuedMarks, writeMark } from '../../offline/marksQueue'
import type { Mark, NewMark, QueuedMark } from './mark'
import { applyOps, clip, newMarkId, sameMarks } from './merge'

export type { Mark, NewMark }
export type MarksApi = {
  /** Sorted by percent, then created_at; the same array as long as nothing changed. */
  bookmarks: Mark[]
  notes: Mark[]
  /** Optimistic; returns the mark with its new id. */
  add: (m: NewMark) => Mark
  update: (id: string, text: string) => void
  remove: (ids: string[]) => void
  /** Undo of remove (same ids). */
  restore: (marks: Mark[]) => void
  /** The server refused a save (4xx), or the list could not be loaded. */
  error: 'load' | 'save' | null
}

type Loaded = { marks: Mark[]; queued: QueuedMark[]; failed: boolean }

const WAIT = 3000
const within = <T,>(p: Promise<T>, fallback: T) => Promise.race([p, new Promise<T>((r) => setTimeout(() => r(fallback), WAIT))])

/** The same array as before while its marks are unchanged. */
function useStable(list: Mark[]): Mark[] {
  const [kept, setKept] = useState(list)
  if (sameMarks(kept, list)) return kept
  setKept(list)
  return list
}

export function useMarks(bookId: number): MarksApi {
  const qc = useQueryClient()
  const query = useQuery({
    queryKey: ['reader', 'marks', bookId],
    queryFn: async (): Promise<Loaded> => {
      // Changes made offline go first, so that the list already has them.
      if (navigator.onLine) await within(flushMarks(), false)
      const queued = await within(queuedMarks(bookId), [])
      try {
        const { marks } = await api<{ marks: Mark[] }>('GET', `/books/${bookId}/marks`)
        void storeCachedMarks(bookId, marks)
        return { marks, queued, failed: false }
      } catch (e) {
        // A failed reload keeps the list that is there; a failed first load shows what is queued.
        const before = qc.getQueryData<Loaded>(['reader', 'marks', bookId])
        if (before && !before.failed) throw e
        return { marks: [], queued, failed: true }
      }
    },
    networkMode: 'always',
    refetchOnReconnect: true,
    staleTime: 0,
    gcTime: 0,
  })

  // The changes of this visit, the latest one per mark. They stay applied, so that a reload which
  // started before a save finished cannot bring back the old state.
  const changes = useRef(new Map<string, QueuedMark>())
  const [local, setLocal] = useState<QueuedMark[]>([])
  const [saveFailed, setSaveFailed] = useState(false)

  const all = useMemo(() => {
    const stored = applyOps(query.data?.marks ?? [], query.data?.queued ?? [], true)
    return applyOps(stored, local.filter((op) => op.bookId === bookId))
  }, [query.data, local, bookId])
  const latest = useRef(all)
  useEffect(() => {
    latest.current = all
  }, [all])

  const perform = useCallback(
    (op: QueuedMark) => {
      const publish = () => setLocal([...changes.current.values()])
      changes.current.set(op.id, op)
      publish()
      setSaveFailed(false)
      void writeMark(op).then((result) => {
        if (result !== 'refused' && result !== 'lost') return
        // Roll back: forget the change and load what the server really has.
        if (changes.current.get(op.id) === op) {
          changes.current.delete(op.id)
          publish()
        }
        setSaveFailed(true)
        void qc.invalidateQueries({ queryKey: ['reader', 'marks', op.bookId] })
      })
    },
    [qc],
  )

  const put = useCallback(
    (mark: Mark, at: string) => perform({ id: mark.id, bookId, op: 'put', mark, at }),
    [bookId, perform],
  )

  const add = useCallback(
    (m: NewMark) => {
      const at = opTime()
      const time = sqlTime(at)
      const mark: Mark = {
        id: newMarkId(),
        kind: m.kind,
        locator: m.locator,
        percent: Math.min(1, Math.max(0, m.percent || 0)),
        label: clip(m.label ?? '', 500),
        quote: clip(m.quote ?? '', 8000),
        text: m.text ?? '',
        created_at: time,
        updated_at: time,
      }
      put(mark, at)
      return mark
    },
    [put],
  )

  const update = useCallback(
    (id: string, text: string) => {
      const pending = changes.current.get(id)
      const mark = pending ? pending.mark : latest.current.find((m) => m.id === id)
      if (!mark || mark.text === text) return
      const at = opTime()
      put({ ...mark, text, updated_at: sqlTime(at) }, at)
    },
    [put],
  )

  const remove = useCallback(
    (ids: string[]) => {
      for (const id of ids) perform({ id, bookId, op: 'delete', at: opTime() })
    },
    [bookId, perform],
  )

  const restore = useCallback(
    (marks: Mark[]) => {
      for (const mark of marks) {
        const at = opTime()
        put({ ...mark, updated_at: sqlTime(at) }, at)
      }
    },
    [put],
  )

  const bookmarks = useStable(all.filter((m) => m.kind === 'bookmark'))
  const notes = useStable(all.filter((m) => m.kind === 'note'))
  const error = saveFailed ? 'save' : query.data?.failed ? 'load' : null
  return useMemo(() => ({ bookmarks, notes, add, update, remove, restore, error }), [bookmarks, notes, add, update, remove, restore, error])
}
