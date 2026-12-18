import { lazy, type ComponentType } from 'react'

const KEY = 'tsundoku.chunkReload'
// A second reload within this window means the reload did not help; give up instead of looping.
const MIN_INTERVAL_MS = 30_000

// Reloads the page once if no reload for a failed chunk was attempted recently.
// Returns whether a reload was started.
export function reloadOnceForStaleChunk(now = Date.now(), reload: () => void = () => window.location.reload()): boolean {
  try {
    const last = Number(sessionStorage.getItem(KEY))
    if (last && now - last < MIN_INTERVAL_MS) return false
    sessionStorage.setItem(KEY, String(now))
  } catch {
    // Storage unavailable: cannot guard against loops, so do not reload.
    return false
  }
  reload()
  return true
}

// Like `lazy`, but a failed import (typically a chunk of an older build after a deploy) reloads
// the page once to fetch the current shell. Suspense keeps showing its fallback meanwhile.
export function lazyWithReload<T extends ComponentType<any>>(factory: () => Promise<{ default: T }>) {
  return lazy(() =>
    factory().catch((err: unknown) => {
      if (reloadOnceForStaleChunk()) return new Promise<{ default: T }>(() => {})
      throw err
    }),
  )
}
