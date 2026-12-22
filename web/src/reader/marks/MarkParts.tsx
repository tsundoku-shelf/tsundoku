// The visible parts of bookmarks and notes on a page: the two buttons of the top bar, the ribbon and the note marker.
import { AnimatePresence, motion, useReducedMotion } from 'motion/react'
import type { MouseEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { IconBookmark, IconNote } from '../icons'
import type { Box } from './place'
import './marks.css'

/** Bookmark (a toggle) and note, for the top bar of every engine. */
export function MarkButtons({ active, onBookmark, onNote, noteOpen }: { active: boolean; onBookmark: () => void; onNote: () => void; noteOpen: boolean }) {
  const { t } = useTranslation()
  // The reader's keys do nothing while a button has the focus. After a click (not a key) it is given back, so that one can read on.
  const run = (fn: () => void) => (e: MouseEvent<HTMLButtonElement>) => {
    if (e.detail > 0) e.currentTarget.blur()
    fn()
  }
  return (
    <>
      <button type="button" className="btn icon rd-ib mk-btn" aria-label={t('reader.marks.bookmark')} aria-pressed={active} title={t(active ? 'reader.marks.removeBookmark' : 'reader.marks.addBookmark')} onClick={run(onBookmark)}>
        <IconBookmark className="mk-btn-icon" fill={active ? 'currentColor' : 'none'} />
      </button>
      <button type="button" className="btn icon rd-ib mk-btn" aria-label={t('reader.marks.addNote')} aria-haspopup="dialog" aria-expanded={noteOpen} title={t('reader.marks.addNote')} onClick={run(onNote)}>
        <IconNote />
      </button>
    </>
  )
}

export type OpenNotes = (ids: string[], anchor?: Box) => void

type CornerProps = {
  /** The outer edge of the page: marks hang at this side. */
  side: 'left' | 'right'
  bookmarked: boolean
  /** Ids of the notes that belong to the page. */
  notes: string[]
  onNotes?: OpenNotes
  /** What the page shows; when it changes, ribbons are simply there or not, only a change on the same page is animated. */
  place?: string | number
}

/** The upper outer corner of a page: the ribbon of a bookmark, and a small marker that opens the notes of the page. */
export function PageCorner({ side, bookmarked, notes, onNotes, place = 0 }: CornerProps) {
  const { t } = useTranslation()
  const reduce = useReducedMotion() ?? false
  return (
    <div className="mk-corner" data-side={side} data-ribbon={bookmarked}>
      <div className="mk-slit" aria-hidden="true">
        <div className="mk-tuck">
          <AnimatePresence key={place} initial={false}>
            {bookmarked && (
              <motion.svg
                key="ribbon"
                className="mk-ribbon"
                viewBox="0 0 20 120"
                preserveAspectRatio="xMidYMax slice"
                initial={{ y: '-100%' }}
                animate={{ y: 0 }}
                exit={{ y: '-100%', transition: { duration: reduce ? 0 : 0.22, ease: [0.5, 0, 0.9, 0.4] } }}
                transition={reduce ? { duration: 0 } : { type: 'spring', stiffness: 380, damping: 19, mass: 0.8 }}
              >
                <path className="mk-ribbon-shade" d="M3 -10H19V118L11 109L3 118Z" />
                <path className="mk-ribbon-body" d="M2 -10H18V116.500L10 107.500L2 116.500Z" />
                <path className="mk-ribbon-fold" d="M13 -10H18V116.500L13 110.900Z" />
              </motion.svg>
            )}
          </AnimatePresence>
        </div>
      </div>
      {notes.length > 0 && (
        <button
          type="button"
          className="mk-pin"
          aria-label={t('reader.marks.openNotes', { count: notes.length })}
          title={t('reader.marks.openNotes', { count: notes.length })}
          onClick={(e) => {
            e.stopPropagation()
            if (e.detail > 0) e.currentTarget.blur()
            onNotes?.(notes, e.currentTarget.getBoundingClientRect())
          }}
        >
          <span>
            <IconNote width={15} height={15} />
            {notes.length > 1 && <b>{notes.length}</b>}
          </span>
        </button>
      )}
    </div>
  )
}
