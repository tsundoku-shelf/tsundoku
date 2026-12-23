// Sends queued reading positions, bookmarks and notes: at start, when the connection returns and when the app comes back
// to the foreground. Afterwards the lists that show progress are refreshed.
import { useQueryClient } from '@tanstack/react-query'
import { useEffect } from 'react'
import { flushMarks } from './marksQueue'
import { flushProgress } from './progressQueue'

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
    const run = async () => {
      if (!navigator.onLine) return
      void flushMarks().then((sent) => {
        if (sent) void qc.invalidateQueries({ queryKey: ['reader', 'marks'] })
      })
      if (await flushProgress()) for (const key of ['books', 'series', 'library', 'spotlight', 'reading', 'home']) void qc.invalidateQueries({ queryKey: [key] })
    }
    const onVisible = () => document.visibilityState === 'visible' && void run()
    void run()
    window.addEventListener('online', run)
    document.addEventListener('visibilitychange', onVisible)
    return () => {
      window.removeEventListener('online', run)
      document.removeEventListener('visibilitychange', onVisible)
    }
  }, [active, qc])
}
