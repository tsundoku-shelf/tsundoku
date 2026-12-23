import { useCallback, useEffect, useRef, useState } from 'react'
import { api } from '../api/client'
import type { Book } from '../api/books'
import { merge, sanitize, scopeKey, type Overrides, type ReaderType, type Scope, type SettingsMap, type SettingsResponse } from './settings'

const SAVE_DELAY = 600
const SCOPES: Scope[] = ['type', 'series', 'book']
/** Scopes more specific than the given one; their values would shadow a change made at it. */
const MORE_SPECIFIC: Record<Scope, Scope[]> = { type: ['series', 'book'], series: ['book'], book: [] }

export type ReaderSettingsApi<T> = {
  /** Effective settings after merging built-in < type < series < book. */
  values: T
  /** Where changes are written to. */
  scope: Scope
  setScope: (s: Scope) => void
  /** A book without a series cannot store a series override. */
  hasSeries: boolean
  /** Which scopes currently hold an override. */
  overridden: Record<Scope, boolean>
  update: (patch: Partial<T>) => void
  /** Removes the override of the selected scope (DELETE). */
  reset: () => void
}

const isEmpty = (o: object) => Object.keys(o).length === 0

/** Sends a settings change; with keepalive it survives the page being closed. */
function send(method: 'PUT' | 'DELETE', key: string, body: object | undefined, keepalive: boolean) {
  const path = `/reader/settings/${key}` // scope ids are [a-z]+:[a-z0-9]+, safe in a path
  if (!keepalive) return api(method, path, body).catch(() => {})
  return fetch(`/api/v1${path}`, {
    method,
    credentials: 'same-origin',
    keepalive: true,
    headers: body ? { 'Content-Type': 'application/json' } : undefined,
    body: body ? JSON.stringify(body) : undefined,
  }).catch(() => {})
}

/**
 * Merged reader settings of one book with optimistic updates. Changes apply immediately and are
 * saved debounced to the selected scope; saving also happens when the page is hidden or closed.
 * `fixed` is for fixed-layout files (PDF): the page-image fields apply whatever the reader type is.
 */
export function useReaderSettings<K extends ReaderType>(book: Book, data: SettingsResponse & { type: K }, fixed = false): ReaderSettingsApi<SettingsMap[K]> {
  const type = data.type
  // Seeded once from the server answer; afterwards the local state is the truth.
  const [initial] = useState<Overrides<K>>(() => ({
    type: sanitize(type, data.type_settings, fixed),
    series: sanitize(type, data.series_settings, fixed),
    book: sanitize(type, data.book_settings, fixed),
  }))
  const [ov, setOv] = useState<Overrides<K>>(initial)
  const ovRef = useRef(ov)
  const hasSeries = book.series_id != null
  const [scope, setScope] = useState<Scope>(() => (!isEmpty(initial.book) ? 'book' : hasSeries && !isEmpty(initial.series) ? 'series' : 'type'))
  const dirty = useRef(new Set<Scope>())
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined)

  const flush = useCallback(
    (keepalive: boolean) => {
      clearTimeout(timer.current)
      for (const s of dirty.current) {
        const key = scopeKey(type, s, book)
        if (!key) continue
        const value = ovRef.current[s]
        if (isEmpty(value)) void send('DELETE', key, undefined, keepalive)
        else void send('PUT', key, value, keepalive)
      }
      dirty.current.clear()
    },
    [type, book],
  )

  const commit = (next: Overrides<K>, changed: Scope[]) => {
    ovRef.current = next
    setOv(next)
    changed.forEach((s) => dirty.current.add(s))
    clearTimeout(timer.current)
    timer.current = setTimeout(() => flush(false), SAVE_DELAY)
  }

  useEffect(() => {
    const onHide = () => {
      if (document.visibilityState === 'hidden') flush(true)
    }
    const onPageHide = () => flush(true)
    document.addEventListener('visibilitychange', onHide)
    window.addEventListener('pagehide', onPageHide)
    return () => {
      document.removeEventListener('visibilitychange', onHide)
      window.removeEventListener('pagehide', onPageHide)
      flush(false)
    }
  }, [flush])

  const update = (patch: Partial<SettingsMap[K]>) => {
    const cur = ovRef.current
    const next: Overrides<K> = { type: { ...cur.type }, series: { ...cur.series }, book: { ...cur.book } }
    next[scope] = { ...cur[scope], ...patch }
    const changed: Scope[] = [scope]
    // A more specific override of the same key would hide this change, so drop it.
    for (const s of MORE_SPECIFIC[scope]) {
      const o = next[s] as Record<string, unknown>
      let touched = false
      for (const k of Object.keys(patch)) {
        if (k in o) {
          delete o[k]
          touched = true
        }
      }
      if (touched) changed.push(s)
    }
    commit(next, changed)
  }

  const reset = () => {
    if (isEmpty(ovRef.current[scope])) return
    commit({ ...ovRef.current, [scope]: {} }, [scope])
  }

  return {
    values: merge(type, ov, fixed),
    scope,
    setScope,
    hasSeries,
    overridden: Object.fromEntries(SCOPES.map((s) => [s, !isEmpty(ov[s])])) as Record<Scope, boolean>,
    update,
    reset,
  }
}
