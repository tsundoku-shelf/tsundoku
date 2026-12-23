import { useCallback, useEffect, useLayoutEffect, useRef } from 'react'
import { PageCorner, type OpenNotes } from '../marks/MarkParts'
import type { PageMarks } from '../marks/match'
import { scrolledFraction } from '../scrolled'
import { ScrollProgress } from '../ScrollProgress'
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
  marks: Map<number, PageMarks>
  onNotes: OpenNotes
}

/** Vertical reading: all pages in one column, images load lazily while scrolling. */
export function Webtoon({ bookId, pages, initialPage, onPage, onTap, jump, marks, onNotes }: Props) {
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

  const watch = useCallback((cb: (fraction: number) => void) => {
    const el = box.current!
    const update = () => cb(scrolledFraction(el.scrollTop, el.clientHeight, el.scrollHeight))
    el.addEventListener('scroll', update, { passive: true })
    // The box resizes with the screen, the column as images arrive.
    const ro = new ResizeObserver(update)
    ro.observe(el)
    ro.observe(el.firstElementChild!)
    return () => {
      el.removeEventListener('scroll', update)
      ro.disconnect()
    }
  }, [])

  return (
    <>
      <div ref={box} className="webtoon" tabIndex={0} onClick={onTap}>
        <div className="webtoon-col">
          {pages.map((p) => (
            <div key={p.n} data-n={p.n} className="webtoon-page" style={p.width > 0 && p.height > 0 ? { aspectRatio: `${p.width} / ${p.height}` } : undefined}>
              <img src={pageUrl(bookId, p.n)} alt="" loading="lazy" decoding="async" draggable={false} />
              {/* No ribbon: the pages are one long strip without an upper edge. */}
              {marks.get(p.n)?.notes.length ? <PageCorner side="right" bookmarked={false} notes={marks.get(p.n)!.notes} onNotes={onNotes} /> : null}
            </div>
          ))}
        </div>
      </div>
      <ScrollProgress fraction={0} watch={watch} onTap={onTap} />
    </>
  )
}
