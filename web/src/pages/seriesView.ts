import { useCallback, useState } from 'react'

export type SeriesView = 'shelf' | 'list'
export const seriesViews: SeriesView[] = ['shelf', 'list']
const KEY = 'tsundoku.seriesView'

/** Shelf or list on series pages: one preference per device, kept in localStorage. */
export function useSeriesView(): [SeriesView, (v: SeriesView) => void] {
  const [view, setView] = useState<SeriesView>(() => {
    try {
      return localStorage.getItem(KEY) === 'list' ? 'list' : 'shelf'
    } catch {
      return 'shelf'
    }
  })
  const set = useCallback((v: SeriesView) => {
    setView(v)
    try {
      localStorage.setItem(KEY, v)
    } catch {
      // Storage may be blocked; the choice then lasts until the page closes.
    }
  }, [])
  return [view, set]
}
