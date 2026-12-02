import { useQueryClient } from '@tanstack/react-query'
import { useCallback, useEffect, useRef } from 'react'
import { api } from '../api'

const DELAY = 1000

/**
 * Saves the reading position: debounced while reading, immediately when the page is hidden or
 * closed (keepalive fetch) and on leaving the reader. Lists that show progress are refreshed on exit.
 */
export function useProgressSaver(bookId: number) {
  const qc = useQueryClient()
  const pending = useRef<{ locator: string; percent: number } | null>(null)
  const sent = useRef<string | null>(null)
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined)

  const flush = useCallback(
    (keepalive: boolean) => {
      clearTimeout(timer.current)
      const p = pending.current
      pending.current = null
      if (!p || p.locator === sent.current) return Promise.resolve()
      sent.current = p.locator
      const body = { locator: p.locator, percent: Math.min(1, Math.max(0, p.percent)) }
      if (keepalive) {
        return fetch(`/api/v1/books/${bookId}/progress`, {
          method: 'PUT',
          credentials: 'same-origin',
          keepalive: true,
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(body),
        }).then(() => {}, () => {})
      }
      return api('PUT', `/books/${bookId}/progress`, body).catch(() => {
        sent.current = null
      })
    },
    [bookId],
  )

  const report = useCallback(
    (locator: string, percent: number) => {
      pending.current = { locator, percent }
      clearTimeout(timer.current)
      timer.current = setTimeout(() => void flush(false), DELAY)
    },
    [flush],
  )

  useEffect(() => {
    const onHide = () => {
      if (document.visibilityState === 'hidden') void flush(true)
    }
    const onPageHide = () => void flush(true)
    document.addEventListener('visibilitychange', onHide)
    window.addEventListener('pagehide', onPageHide)
    return () => {
      document.removeEventListener('visibilitychange', onHide)
      window.removeEventListener('pagehide', onPageHide)
      // On exit: send what is left, then refresh everything that shows progress.
      void flush(false).then(() => {
        for (const key of ['books', 'series', 'library', 'spotlight']) void qc.invalidateQueries({ queryKey: [key] })
      })
    }
  }, [flush, qc])

  return report
}
