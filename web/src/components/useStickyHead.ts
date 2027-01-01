import { useCallback, useLayoutEffect, useState } from 'react'
import { useMedia } from './shelf/spines'

// Keep in step with the media query of .lib-head (pages/library.css).
const STICKY_QUERY = '(min-width: 721px) and (min-height: 560px)'
const SITE_HEADER = 64

/**
 * The head row of a library page (.lib-head) sticks under the site header on larger windows. This measures both and puts
 * `--site-header-h` and `--lib-head-bottom` (lower edge of everything stuck) on the root element, and marks the head
 * with `data-stuck` while it is stuck.
 */
export function useStickyHead() {
  const [head, ref] = useState<HTMLDivElement | null>(null)
  const [bottom, setBottom] = useState(SITE_HEADER)
  const sticky = useMedia(STICKY_QUERY)

  useLayoutEffect(() => {
    if (!head) return
    const root = document.documentElement
    const header = document.querySelector<HTMLElement>('.site-header')
    let top = SITE_HEADER
    // The attribute is written on the element, so scrolling never renders the page.
    const check = () => head.toggleAttribute('data-stuck', sticky && window.scrollY > 0 && head.getBoundingClientRect().top <= top + 0.5)
    const measure = () => {
      top = header?.getBoundingClientRect().height ?? SITE_HEADER
      const total = Math.floor(sticky ? top + head.getBoundingClientRect().height : top)
      root.style.setProperty('--site-header-h', `${top}px`)
      root.style.setProperty('--lib-head-bottom', `${total}px`)
      setBottom(total)
      check()
    }
    measure()
    const ro = new ResizeObserver(measure)
    ro.observe(head, { box: 'border-box' })
    if (header) ro.observe(header, { box: 'border-box' })
    window.addEventListener('scroll', check, { passive: true })
    return () => {
      ro.disconnect()
      window.removeEventListener('scroll', check)
      head.removeAttribute('data-stuck')
      root.style.removeProperty('--site-header-h')
      root.style.removeProperty('--lib-head-bottom')
    }
  }, [head, sticky])

  /** For a change of content made from the stuck head: the new content starts at its top, not somewhere in the middle. */
  const toTop = useCallback(() => {
    if (window.scrollY > 0 && window.matchMedia?.(STICKY_QUERY).matches) window.scrollTo({ top: 0, behavior: 'instant' })
  }, [])

  return { ref, bottom, toTop }
}
