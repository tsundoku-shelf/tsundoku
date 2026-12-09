import { pageUrl } from './preload'
import type { PageInfo } from '../types'

/**
 * One page: the image and, under it, the page number, which belongs to the page and turns with it.
 * `half` shows one half of a wide page (the two slots of a spread are drawn separately on a curl).
 */
export function ComicPage({ bookId, page, half, eager = true, numbers = true }: { bookId: number; page: PageInfo; half?: 'left' | 'right'; eager?: boolean; numbers?: boolean }) {
  const src = pageUrl(bookId, page.n)
  if (!half) {
    return (
      <div className="cpage">
        <div className={numbers ? 'cpage-img' : 'cpage-img cpage-img-full'}>
          <img src={src} alt="" draggable={false} decoding="async" loading={eager ? 'eager' : 'lazy'} />
        </div>
        {numbers && <span className="cpage-num">{page.n}</span>}
      </div>
    )
  }
  // A box twice as wide as the slot, shifted so that only the requested half shows.
  const shift = half === 'left' ? '0' : '-100%'
  return (
    <div className="cpage cpage-half">
      <div className="cpage-wide" style={{ left: shift }}>
        <div className={numbers ? 'cpage-img' : 'cpage-img cpage-img-full'}>
          <img src={src} alt="" draggable={false} decoding="async" />
        </div>
        {numbers && <span className="cpage-num">{page.n}</span>}
      </div>
    </div>
  )
}
