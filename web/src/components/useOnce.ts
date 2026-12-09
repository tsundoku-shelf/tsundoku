import { useRef } from 'react'

/**
 * Guards an action against a double tap. The returned function runs `fn` unless an earlier call is
 * still running. The guard is a ref, so it works before the next render has disabled the button.
 * It is released when the promise `fn` returns settles; a plain function releases it shortly after.
 */
export function useOnce() {
  const busy = useRef(false)
  return (fn: () => unknown): boolean => {
    if (busy.current) return false
    busy.current = true
    const release = () => { busy.current = false }
    try {
      const r = fn()
      if (r instanceof Promise) void r.then(release, release)
      else setTimeout(release, 400)
    } catch (e) {
      release()
      throw e
    }
    return true
  }
}
