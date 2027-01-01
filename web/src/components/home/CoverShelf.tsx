import { motion } from 'motion/react'
import { useRef } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import type { Book } from '../../api/books'
import { bookDetailPath } from '../bookMeta'
import { toggleProps, useQuickRead } from '../quickRead'
import { Cover } from '../shelf/Cover'
import { useWidth } from '../shelf/rows'
import { Tag } from '../shelf/Shelf'
import { ShelfBoard } from '../shelf/ShelfBoard'
import { COMPACT_QUERY, useMedia } from '../shelf/spines'
import { stateOf } from '../shelf/state'

/** Covers on a shelf board, only as many as fit, so the row never runs under the aside. */
export function CoverShelf({ books, label, showFormat = false }: { books: Book[]; label: string; /** Standalone books show the format, not the author (the shelf of one author). */ showFormat?: boolean }) {
  const { t, i18n } = useTranslation()
  const toggle = useQuickRead({ hold: true })
  const num = new Intl.NumberFormat(i18n.language)
  const root = useRef<HTMLDivElement>(null)
  const width = useWidth(root)
  const compact = useMedia(COMPACT_QUERY)
  const cover = compact ? 61 : 91
  const gap = compact ? 10 : 14
  const fit = Math.max(1, Math.floor((width - 24 + gap) / (cover + gap)))
  // Title and tag under a cover, as in the library.
  const caption = (b: Book) => {
    const volume = b.series_id != null && b.series_title && b.number != null
    const title = volume ? b.series_title! : b.title
    const author = showFormat ? undefined : b.authors[0]?.display_name || b.authors[0]?.name
    // Phones have room for the short form only.
    const text = !volume ? author || b.format.toUpperCase() : compact ? t('library.spineVolume', { n: num.format(b.number!) }) : t('home.next.volume', { number: num.format(b.number!) })
    const target = { kind: 'book', id: b.id, seriesId: b.series_id, title: b.title } as const
    return { title, tag: { text, toggle: toggleProps(t, target, stateOf(b.progress?.percent ?? 0) === 'read', toggle) } }
  }
  return (
    <div ref={root} className="shelf new-shelf">
      <div className="shelf-scroll" role="group" aria-label={label}>
        <div className="shelf-inner">
          <motion.ul className="new-row" initial="hidden" animate="shown" variants={{ shown: { transition: { staggerChildren: 0.04 } } }}>
            {width > 0 &&
              books.slice(0, fit).map((b) => (
                <motion.li key={b.id} variants={{ hidden: { opacity: 0, y: 12 }, shown: { opacity: 1, y: 0 } }}>
                  <Link to={bookDetailPath(b)} className="cover-link" aria-label={t('library.openVolume', { title: b.title })}>
                    <Cover src={b.cover_url} title={b.title} />
                  </Link>
                </motion.li>
              ))}
          </motion.ul>
          <ShelfBoard />
          {/* Below the board, one under each cover; outside the animated row, so a toggle replays nothing. */}
          <div className="shelf-tags">
            {width > 0 &&
              books.slice(0, fit).map((b) => {
                const { title, tag } = caption(b)
                return (
                  <div key={b.id} className="shelf-tag-cell" style={{ width: 'calc(var(--shelf-h) * 2 / 3)' }}>
                    <span className="cap-title cap-title-wrap" title={title}>
                      {title}
                    </span>
                    <Tag tag={tag} />
                  </div>
                )
              })}
          </div>
        </div>
      </div>
    </div>
  )
}
