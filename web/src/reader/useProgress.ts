import { useQueryClient } from '@tanstack/react-query'
import { useCallback, useEffect, useRef, useState } from 'react'
import { api } from '../api/client'
import { updateCachedProgress } from '../offline/cache'
import { queueProgress } from '../offline/progressQueue'
import { holdOpen } from '../offline/removeRead'
import { offlineBooks, setKeepRead } from '../offline/store'
import { createReadingClock } from './readingTime'

const DELAY = 1000

/**
 * Saves the reading position: debounced while reading, immediately when the page is hidden or
 * closed (keepalive fetch) and on leaving the reader. Lists that show progress are refreshed on exit.
 * A position that cannot be sent (offline, server unreachable) goes to the offline queue and is sent
 * later (offline/sync.ts); a downloaded book also keeps it for reopening offline.
 * Unless the book is already `started`, nothing is saved or sent before it was open for a while
 * (readingTime.ts): a short look does not mark it as started.
 */
export function useProgressSaver(bookId: number, started: boolean) {
  const qc = useQueryClient()
  const [clock] = useState(() => createReadingClock(started, document.visibilityState === 'visible', performance.now()))
  const pending = useRef<{ locator: string; percent: number } | null>(null)
  const sent = useRef<string | null>(null)
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined)
  const held = useRef(false)
  const inFlight = useRef<Promise<unknown>>(Promise.resolve())

  const send = useCallback(
    (keepalive: boolean) => {
      const p = pending.current
      pending.current = null
      if (!p || p.locator === sent.current) return Promise.resolve()
      sent.current = p.locator
      const body = { locator: p.locator, percent: Math.min(1, Math.max(0, p.percent)) }
      const readAt = new Date().toISOString()
      void updateCachedProgress(bookId, body.locator, body.percent, readAt)
      // Being read again: once finished, it counts as read anew ("remove read books").
      if (body.percent < 0.999 && offlineBooks()?.some((b) => b.bookId === bookId && b.keepRead)) void setKeepRead(bookId, false).catch(() => {})
      const later = () => queueProgress({ bookId, locator: body.locator, percent: body.percent, updatedAt: readAt })
      if (!navigator.onLine) return later()
      if (keepalive) {
        return fetch(`/api/v1/books/${bookId}/progress`, {
          method: 'PUT',
          credentials: 'same-origin',
          keepalive: true,
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(body),
        }).then(() => {}, later)
      }
      return api('PUT', `/books/${bookId}/progress`, body).catch((e) => {
        // A refusal by the server is not retried; only a connection that failed.
        if (e instanceof TypeError) return later()
        sent.current = null
      })
    },
    [bookId],
  )

  const flush = useCallback(
    (keepalive: boolean) => {
      clearTimeout(timer.current)
      // Too early: the position stays pending until the clock has run out.
      if (held.current || clock.remaining(performance.now()) > 0) return Promise.resolve()
      const sending = send(keepalive)
      inFlight.current = Promise.all([inFlight.current, sending])
      return sending
    },
    [send, clock],
  )

  // Held while the file is changed on the server, which moves the stored positions: what this session
  // has goes out first, and nothing after it (the session is replaced once the file changed).
  const hold = useCallback(
    async (on: boolean) => {
      if (on) {
        void flush(false)
        held.current = true
        await inFlight.current
      } else {
        held.current = false
        await flush(false)
      }
    },
    [flush],
  )

  const report = useCallback(
    (locator: string, percent: number) => {
      pending.current = { locator, percent }
      clock.report(performance.now())
      clearTimeout(timer.current)
      timer.current = setTimeout(() => void flush(false), DELAY)
    },
    [flush, clock],
  )

  useEffect(() => {
    let wake: ReturnType<typeof setTimeout> | undefined
    // Sends what is pending as soon as the book counts as started, without another page turn.
    const wait = () => {
      const rest = clock.remaining(performance.now())
      if (rest > 0) wake = setTimeout(wait, rest)
      else void flush(false)
    }
    const onVisibility = () => {
      clearTimeout(wake)
      if (document.visibilityState === 'hidden') {
        clock.hide(performance.now())
        void flush(true)
      } else {
        clock.show(performance.now())
        if (clock.remaining(performance.now()) > 0) wait()
      }
    }
    if (document.visibilityState === 'visible') {
      clock.show(performance.now())
      if (clock.remaining(performance.now()) > 0) wait()
    } else clock.hide(performance.now())
    const onPageHide = () => void flush(true)
    document.addEventListener('visibilitychange', onVisibility)
    window.addEventListener('pagehide', onPageHide)
    return () => {
      clearTimeout(wake)
      document.removeEventListener('visibilitychange', onVisibility)
      window.removeEventListener('pagehide', onPageHide)
      // On exit: send what is left, then refresh everything that shows progress.
      void flush(false).then(() => {
        for (const key of ['books', 'series', 'library', 'spotlight', 'reading', 'home']) void qc.invalidateQueries({ queryKey: [key] })
      })
      // The book counts as open until the last position is out; the release then removes it if it is read.
      const release = holdOpen(bookId)
      void inFlight.current.finally(release).catch(() => {})
    }
  }, [bookId, flush, qc, clock])

  return { report, hold }
}
