/**
 * Page scroll lock shared by every modal. A counter is used instead of saving and restoring the
 * previous body overflow: with overlapping dialogs that close out of order, the second one would
 * "restore" the already locked value and leave the page unscrollable for good.
 */
let locks = 0

/** Locks page scroll and returns an idempotent release function. */
export function lockScroll(): () => void {
  if (locks++ === 0) document.body.style.overflow = 'hidden'
  let released = false
  return () => {
    if (released) return
    released = true
    if (locks > 0 && --locks === 0) document.body.style.overflow = ''
  }
}

/** Clears a stale lock: overflow is hidden although no modal dialog is open any more. */
export function healScrollLock(): void {
  if (typeof document === 'undefined') return
  if (document.body.style.overflow !== 'hidden') return
  if (document.querySelector('[aria-modal="true"]')) return
  locks = 0
  document.body.style.overflow = ''
}

// Self-heal on the next touch or scroll attempt; the check is cheap and exits early.
if (typeof document !== 'undefined') {
  window.addEventListener('touchstart', healScrollLock, { passive: true, capture: true })
  window.addEventListener('wheel', healScrollLock, { passive: true, capture: true })
}
