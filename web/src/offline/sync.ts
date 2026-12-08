// Sends queued reading positions: at start, when the connection returns and when the app comes back
// to the foreground. Afterwards the lists that show progress are refreshed.
import { useQueryClient } from '@tanstack/react-query'
import { useEffect } from 'react'
import { flushProgress } from './progressQueue'

/** Active while a user is signed in. */
export function useProgressSync(active: boolean) {
  const qc = useQueryClient()
  useEffect(() => {
    if (!active) return
    const run = async () => {
      if (!navigator.onLine) return
      if (await flushProgress()) for (const key of ['books', 'series', 'library', 'spotlight']) void qc.invalidateQueries({ queryKey: [key] })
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
