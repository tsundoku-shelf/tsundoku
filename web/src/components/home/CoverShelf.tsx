import { motion } from 'motion/react'
import { useRef } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import type { Book } from '../../api/books'
import { bookDetailPath } from '../bookMeta'
import { Cover } from '../shelf/Cover'
import { useWidth } from '../shelf/rows'
import { ShelfBoard } from '../shelf/ShelfBoard'
import { COMPACT_QUERY, useMedia } from '../shelf/spines'
import { ReadToggle } from './ReadToggle'

/** Covers on a shelf board, only as many as fit, so the row never runs under the aside. */
export function CoverShelf({ books, label }: { books: Book[]; label: string }) {
  const { t } = useTranslation()
  const root = useRef<HTMLDivElement>(null)
  const width = useWidth(root)
  const compact = useMedia(COMPACT_QUERY)
  const cover = compact ? 61 : 91
  const gap = compact ? 10 : 14
  const fit = Math.max(1, Math.floor((width - 24 + gap) / (cover + gap)))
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
          <div className="new-toggles">
            {width > 0 &&
              books.slice(0, fit).map((b) => (
                <div key={b.id}>
                  <ReadToggle book={b} />
                </div>
              ))}
          </div>
        </div>
      </div>
    </div>
  )
}
