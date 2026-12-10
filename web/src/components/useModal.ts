import { useEffect, useRef, type RefObject } from 'react'
import { lockScroll } from './scrollLock'
import { useBackClose } from './useBackClose'

const FOCUSABLE = 'a[href], button:not(:disabled), input:not(:disabled), select:not(:disabled), textarea:not(:disabled), [tabindex]:not([tabindex="-1"])'

/**
 * Modal behaviour for a dialog element: focus moves in when it opens and returns to the opener
 * afterwards, Tab stays inside, Escape closes, and the page behind does not scroll.
 */
export function useModal(root: RefObject<HTMLElement | null>, onClose: () => void) {
  const close = useRef(onClose)
  useBackClose(true, onClose)
  useEffect(() => {
    close.current = onClose
  })
  useEffect(() => {
    const el = root.current
    const before = document.activeElement as HTMLElement | null
    const unlock = lockScroll()
    const items = () => [...(el?.querySelectorAll<HTMLElement>(FOCUSABLE) ?? [])].filter((x) => x.offsetParent !== null)
    ;(items()[0] ?? el)?.focus()
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.stopPropagation()
        close.current()
        return
      }
      if (e.key !== 'Tab' || !el) return
      const list = items()
      if (list.length === 0) return
      const first = list[0]
      const last = list[list.length - 1]
      const active = document.activeElement
      if (e.shiftKey && (active === first || active === el)) {
        e.preventDefault()
        last.focus()
      } else if (!e.shiftKey && (active === last || !el.contains(active))) {
        e.preventDefault()
        first.focus()
      }
    }
    document.addEventListener('keydown', onKey)
    return () => {
      document.removeEventListener('keydown', onKey)
      unlock()
      before?.focus?.()
    }
  }, [root])
}
