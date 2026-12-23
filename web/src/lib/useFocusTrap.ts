import { type KeyboardEvent, type RefObject } from 'react'

const FOCUSABLE = 'a[href], button:not(:disabled), input:not(:disabled), select:not(:disabled), textarea:not(:disabled), [tabindex]:not([tabindex="-1"])'

/**
 * Keeps Tab inside a dialog: the returned handler goes on the dialog element's `onKeyDown` and wraps
 * from the last focusable element to the first and back. With `holdWhenEmpty`, Tab does nothing in a
 * dialog without focusable elements instead of leaving it.
 */
export function useFocusTrap(root: RefObject<HTMLElement | null>, { holdWhenEmpty = false }: { holdWhenEmpty?: boolean } = {}) {
  return (e: KeyboardEvent) => {
    if (e.key !== 'Tab' || !root.current) return
    const items = [...root.current.querySelectorAll<HTMLElement>(FOCUSABLE)].filter((el) => el.offsetParent !== null)
    if (items.length === 0) {
      if (holdWhenEmpty) e.preventDefault()
      return
    }
    const first = items[0]
    const last = items[items.length - 1]
    if (e.shiftKey && (document.activeElement === first || document.activeElement === root.current)) {
      e.preventDefault()
      last.focus()
    } else if (!e.shiftKey && document.activeElement === last) {
      e.preventDefault()
      first.focus()
    }
  }
}
