import { useEffect, useLayoutEffect, useRef } from 'react'
import type { PageInfo } from '../types'
import { pageUrl } from './preload'

type Props = {
  bookId: number
  pages: PageInfo[]
  /** Page to scroll to on mount. */
  initialPage: number
  onPage: (n: number) => void
  onTap: () => void
  /** Scroll request from the slider/thumbnails: changes with `nonce`. */
  jump: { page: number; nonce: number } | null
}

/** Vertical reading: all pages in one column, images load lazily while scrolling. */
export function Webtoon({ bookId, pages, initialPage, onPage, onTap, jump }: Props) {
  const box = useRef<HTMLDivElement>(null)
  const current = useRef(initialPage)
  const start = useRef(initialPage)
  const onPageRef = useRef(onPage)
  useLayoutEffect(() => {
    onPageRef.current = onPage
  })

  const scrollTo = (n: number) => {
    box.current?.querySelector<HTMLElement>(`[data-n="${n}"]`)?.scrollIntoView({ block: 'start' })
  }

  useLayoutEffect(() => {
    scrollTo(start.current)
    box.current?.focus({ preventScroll: true })
  }, [])

  useEffect(() => {
    if (jump) scrollTo(jump.page)
  }, [jump])

  // The page crossing a thin band in the middle of the viewport is the current one.
  useEffect(() => {
    const el = box.current
    if (!el) return
    const io = new IntersectionObserver(
      (entries) => {
        for (const e of entries) {
          if (!e.isIntersecting) continue
          const n = Number((e.target as HTMLElement).dataset.n)
          if (n !== current.current) {
            current.current = n
            onPageRef.current(n)
          }
        }
      },
      { root: el, rootMargin: '-49% 0px -49% 0px' },
    )
    el.querySelectorAll('[data-n]').forEach((c) => io.observe(c))
    return () => io.disconnect()
  }, [pages])

  return (
    <div ref={box} className="webtoon" tabIndex={0} onClick={onTap}>
      <div className="webtoon-col">
        {pages.map((p) => (
          <div key={p.n} data-n={p.n} className="webtoon-page" style={p.width > 0 && p.height > 0 ? { aspectRatio: `${p.width} / ${p.height}` } : undefined}>
            <img src={pageUrl(bookId, p.n)} alt="" loading="lazy" decoding="async" draggable={false} />
          </div>
        ))}
      </div>
    </div>
  )
}
