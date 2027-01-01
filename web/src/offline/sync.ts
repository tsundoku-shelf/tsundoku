// Sends queued reading positions, bookmarks and notes: at start, when the connection returns and when the app comes back
// to the foreground. Afterwards the lists that show progress are refreshed, read books are removed
// from the device, if that is turned on, and new volumes of followed series are downloaded.
import { useQueryClient } from '@tanstack/react-query'
import { useEffect } from 'react'
import { syncFollows } from './follow'
import { flushMarks } from './marksQueue'
import { flushProgress } from './progressQueue'
import { tidyRead } from './removeRead'

/** Coming back to the app asks the server about the saved books at most this often. */
const TIDY_EVERY = 60_000
/** The same for new volumes of followed series, and how often they are looked for while the app is visible. */
const FOLLOW_AFTER = 5 * 60_000
const FOLLOW_EVERY = 15 * 60_000

/** Active while a user is signed in. */
export function useProgressSync(userId: number | null) {
  const qc = useQueryClient()
  useEffect(() => {
    if (userId === null) {
      // Started without a connection: once it is back, ask who is signed in; that makes this active.
      const ask = () => void qc.refetchQueries({ queryKey: ['auth'] })
      window.addEventListener('online', ask)
      return () => window.removeEventListener('online', ask)
    }
    let tidied = 0
    let followed = 0
    const run = async (tidy: boolean, follow: boolean) => {
      if (!navigator.onLine) return
      if (tidy) tidied = Date.now()
      if (follow) followed = Date.now()
      const marks = flushMarks().then((sent) => {
        if (sent) void qc.invalidateQueries({ queryKey: ['reader', 'marks'] })
      })
      const progress = flushProgress().then((sent) => {
        if (sent) for (const key of ['books', 'series', 'library', 'spotlight', 'reading', 'home']) void qc.invalidateQueries({ queryKey: [key] })
      })
      // Only after both: a book with something unsent stays on the device.
      await Promise.allSettled([marks, progress])
      // First, as it may free space.
      if (tidy) await tidyRead()
      if (follow) await syncFollows(userId)
    }
    const again = () => void run(Date.now() - tidied >= TIDY_EVERY, Date.now() - followed >= FOLLOW_AFTER)
    const onOnline = () => void run(true, true)
    const onVisible = () => document.visibilityState === 'visible' && again()
    const timer = setInterval(() => document.visibilityState === 'visible' && void run(Date.now() - tidied >= TIDY_EVERY, true), FOLLOW_EVERY)
    void run(true, true)
    window.addEventListener('online', onOnline)
    document.addEventListener('visibilitychange', onVisible)
    return () => {
      clearInterval(timer)
      window.removeEventListener('online', onOnline)
      document.removeEventListener('visibilitychange', onVisible)
    }
  }, [userId, qc])
}
