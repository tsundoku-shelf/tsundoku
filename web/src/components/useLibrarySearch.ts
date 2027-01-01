import { useCallback, useEffect, useState } from 'react'
import { useSearchParams } from 'react-router'

const DEBOUNCE_MS = 200

/** The search text of a library page: kept in the field at once, in the URL (`?q=`, replacing the history entry) and
 * as `q` for the request (trimmed, debounced). Coming back to the page restores the search from the URL.
 * `onNewQuery` is told when typing or clearing changed `q`, not when the URL did (first load, Back, a link). */
export function useLibrarySearch(onNewQuery?: () => void) {
  const [params, setParams] = useSearchParams()
  const urlQ = (params.get('q') ?? '').trim()
  const [text, setText] = useState(params.get('q') ?? '')
  const [q, setQ] = useState(urlQ)

  // The URL changed from outside (a link, Back): follow it. Our own writes already match q.
  const [seen, setSeen] = useState(urlQ)
  if (urlQ !== seen) {
    setSeen(urlQ)
    if (urlQ !== q) {
      setText(urlQ)
      setQ(urlQ)
    }
  }

  // Typing is debounced; emptying the field applies at once.
  const change = useCallback((v: string) => {
    setText(v)
    if (v.trim() === '') setQ('')
  }, [])
  useEffect(() => {
    const next = text.trim()
    if (next === q || next === '') return
    const timer = setTimeout(() => setQ(next), DEBOUNCE_MS)
    return () => clearTimeout(timer)
  }, [text, q])

  useEffect(() => {
    if (urlQ === q) return
    onNewQuery?.()
    setParams(
      (p) => {
        if (q) p.set('q', q)
        else p.delete('q')
        return p
      },
      { replace: true },
    )
    // urlQ is deliberately left out: only a new q writes the URL.
  }, [q, setParams]) // eslint-disable-line react-hooks/exhaustive-deps

  const clear = useCallback(() => change(''), [change])
  return { text, setText: change, q, clear }
}
