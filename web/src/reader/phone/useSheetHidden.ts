// Keeps `--sheet-hidden` on a bottom sheet: the part of its scroll body that lies below the viewport
// at half height, so the body can be scrolled until its last row is visible. Kept out of Sheet.tsx
// so the book reader can use it without pulling in phone.css.
import { useLayoutEffect, type RefObject } from 'react'

type SnapName = 'closed' | 'half' | 'full'

/**
 * `hidden` is the px of the sheet below the viewport at half height (`yOf('half')`). Growing the
 * value is applied at once (it never moves the scroll position); shrinking it would clamp scrollTop
 * and make the content jump, so it waits until the slide transition has ended. While closing the value stays.
 */
export function useSheetHidden(el: RefObject<HTMLElement | null>, snap: SnapName, hidden: number) {
  useLayoutEffect(() => {
    const node = el.current
    if (!node) return
    const cur = parseFloat(node.style.getPropertyValue('--sheet-hidden')) || 0
    const target = snap === 'closed' ? cur : snap === 'full' ? 0 : hidden
    const apply = () => node.style.setProperty('--sheet-hidden', `${target}px`)
    if (target >= cur || window.matchMedia('(prefers-reduced-motion: reduce)').matches) {
      apply()
      return
    }
    let timer = 0
    const done = () => {
      window.clearTimeout(timer)
      node.removeEventListener('transitionend', onEnd)
      apply()
    }
    const onEnd = (e: TransitionEvent) => {
      if (e.target === node && e.propertyName === 'transform') done()
    }
    node.addEventListener('transitionend', onEnd)
    timer = window.setTimeout(done, 350) // no transition ran (or it was cancelled)
    return () => {
      window.clearTimeout(timer)
      node.removeEventListener('transitionend', onEnd)
    }
  }, [el, snap, hidden])
}
