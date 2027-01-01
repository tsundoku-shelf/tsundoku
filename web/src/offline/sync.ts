// Sends queued reading positions, bookmarks and notes: at start, when the connection returns and when the app comes back
// to the foreground. Afterwards the lists that show progress are refreshed and read books are removed
// from the device, if that is turned on.
import { useQueryClient } from '@tanstack/react-query'
import { useEffect } from 'react'
import { flushMarks } from './marksQueue'
import { flushProgress } from './progressQueue'
import { tidyReadSoon } from './removeRead'

/** Coming back to the app asks the server about the saved books at most this often. */
const TIDY_EVERY = 60_000

/** Active while a user is signed in. */
export function useProgressSync(active: boolean) {
  const qc = useQueryClient()
  useEffect(() => {
    if (!active) {
      // Started without a connection: once it is back, ask who is signed in; that makes this active.
      const ask = () => void qc.refetchQueries({ queryKey: ['auth'] })
      window.addEventListener('online', ask)
      return () => window.removeEventListener('online', ask)
    }
    let tidied = 0
    const run = async (tidy: boolean) => {
      if (!navigator.onLine) return
      const marks = flushMarks().then((sent) => {
        if (sent) void qc.invalidateQueries({ queryKey: ['reader', 'marks'] })
      })
      const progress = flushProgress().then((sent) => {
        if (sent) for (const key of ['books', 'series', 'library', 'spotlight', 'reading', 'home']) void qc.invalidateQueries({ queryKey: [key] })
      })
      // Only after both: a book with something unsent stays on the device.
      await Promise.allSettled([marks, progress])
      if (!tidy) return
      tidied = Date.now()
      tidyReadSoon()
    }
    const onOnline = () => void run(true)
    const onVisible = () => document.visibilityState === 'visible' && void run(Date.now() - tidied >= TIDY_EVERY)
    void run(true)
    window.addEventListener('online', onOnline)
    document.addEventListener('visibilitychange', onVisible)
    return () => {
      window.removeEventListener('online', onOnline)
      document.removeEventListener('visibilitychange', onVisible)
    }
  }, [active, qc])
}
