// The panel with the lists of bookmarks and notes: head with tabs, the lists, and the drawer around it on wide screens.
// The text books and PDFs put the table of contents in front (book/Panels.tsx).
import { AnimatePresence, motion } from 'motion/react'
import { useEffect, useRef, useState, type KeyboardEvent, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { segStyle } from '../../components/seg'
import { useBackClose } from '../../components/useBackClose'
import { IconClose, IconNote } from '../icons'
import { markDate, UNDO_MS, withRemoved } from './match'
import type { Mark, MarksApi } from './useMarks'
import { useMarkTabs, type PanelTab } from './useMarkTabs'
import './marks.css'

const EASE = [0.2, 0.8, 0.2, 1] as const

/** Head (tabs, close button) and body of the panel. */
export function PanelFrame({ tabs, tab, onTab, onClose, label, children }: { tabs: PanelTab[]; tab: string; onTab: (id: string) => void; onClose: () => void; label: string; children: ReactNode }) {
  const { t } = useTranslation()
  const at = tabs.findIndex((x) => x.id === tab)
  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    const d = e.key === 'ArrowRight' ? 1 : e.key === 'ArrowLeft' ? -1 : 0
    if (!d) return
    e.preventDefault()
    const next = (at + d + tabs.length) % tabs.length
    onTab(tabs[next].id)
    e.currentTarget.querySelectorAll<HTMLElement>('[role="tab"]')[next]?.focus()
  }
  return (
    <>
      <div className="bk-drawer-head">
        <div role="tablist" aria-label={label} className="seg bk-tabs" style={segStyle(tabs.length, at)} onKeyDown={onKeyDown}>
          {tabs.map((k) => (
            <button key={k.id} role="tab" type="button" id={`bk-tab-${k.id}`} aria-selected={tab === k.id} aria-controls="bk-tabpanel" tabIndex={tab === k.id ? 0 : -1} onClick={() => onTab(k.id)}>
              <span>{k.label}</span>
              {!!k.count && <span className="n">{k.count}</span>}
            </button>
          ))}
        </div>
        <button type="button" className="btn icon rd-ib" aria-label={t('reader.book.close')} onClick={onClose}>
          <IconClose />
        </button>
      </div>
      <div id="bk-tabpanel" role="tabpanel" aria-labelledby={`bk-tab-${tab}`} className="bk-drawer-body">
        {children}
      </div>
    </>
  )
}

/** The panel as a drawer at the left edge (wide screens). */
export function SideDrawer({ open, onClose, label, children }: { open: boolean; onClose: () => void; label: string; children: ReactNode }) {
  useBackClose(open, onClose)
  return (
    <AnimatePresence>
      {open && (
        <>
          <motion.div className="rd-dim" initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0 }} transition={{ duration: 0.2 }} onClick={onClose} aria-hidden="true" />
          <motion.aside className="rd-side left bk-drawer" role="dialog" aria-label={label} initial={{ x: '-100%' }} animate={{ x: 0 }} exit={{ x: '-100%' }} transition={{ duration: 0.28, ease: EASE }}>
            {children}
          </motion.aside>
        </>
      )}
    </AnimatePresence>
  )
}

/** What the lists need from the engine they are shown in. */
export type MarksView = {
  marks: MarksApi
  /** "Page 12", or the share of the book while the page is not known. */
  pageText: (m: Pick<Mark, 'locator' | 'percent'>) => string
  /** Small picture of the page (comics, PDF). */
  thumb?: (m: Mark) => ReactNode
  onJump: (m: Mark) => void
  onOpenNote: (m: Mark) => void
}

function useFormats() {
  const { i18n } = useTranslation()
  const percent = new Intl.NumberFormat(i18n.language, { style: 'percent' })
  const [year] = useState(() => new Date().getFullYear())
  return {
    percent: (m: Mark) => percent.format(m.percent),
    date: (m: Mark) => {
      const d = markDate(m.created_at)
      return d ? new Intl.DateTimeFormat(i18n.language, { day: 'numeric', month: 'short', ...(d.getFullYear() === year ? {} : { year: 'numeric' }) }).format(d) : ''
    },
  }
}

/** A line of facts, separated by dots. */
const facts = (...xs: (string | false | undefined)[]) => [...new Set(xs.filter(Boolean))].join(' · ')

export function BookmarkList({ view }: { view: MarksView }) {
  const { t } = useTranslation()
  const fmt = useFormats()
  const { marks, pageText, thumb } = view
  // Removed rows stay for a moment as a line with "undo".
  const [removed, setRemoved] = useState<Mark[]>([])
  const timers = useRef(new Set<ReturnType<typeof setTimeout>>())
  useEffect(() => {
    const all = timers.current
    return () => all.forEach(clearTimeout)
  }, [])
  const remove = (m: Mark) => {
    marks.remove([m.id])
    setRemoved((r) => [...r, m])
    const timer = setTimeout(() => {
      timers.current.delete(timer)
      setRemoved((r) => r.filter((x) => x !== m))
    }, UNDO_MS)
    timers.current.add(timer)
  }
  const rows = withRemoved(marks.bookmarks, removed)
  if (rows.length === 0) return <Empty title={t('reader.book.toc.noBookmarks')} hint={t('reader.marks.bookmarksHint')} />
  return (
    <ul className="mk-list">
      {rows.map(({ mark: m, removed: gone }) => {
        const page = pageText(m)
        return gone ? (
          <li key={m.id} className="mk-row mk-gone" role="status">
            <span>{t('reader.marks.bookmarkRemoved')}</span>
            <button
              type="button"
              className="mk-undo"
              onClick={() => {
                marks.restore([m])
                setRemoved((r) => r.filter((x) => x !== m))
              }}
            >
              {t('reader.marks.undo')}
            </button>
          </li>
        ) : (
          <li key={m.id} className="mk-row">
            <button type="button" className="mk-go" onClick={() => view.onJump(m)}>
              {thumb && <span className="mk-thumb">{thumb(m)}</span>}
              <span className="mk-main">
                <span className="mk-title">{m.label || page}</span>
                <span className="mk-meta">{facts(!!m.label && page, fmt.percent(m), fmt.date(m))}</span>
              </span>
            </button>
            <button type="button" className="btn icon rd-ib mk-act" aria-label={t('reader.marks.removeOne', { place: page })} title={t('reader.marks.removeBookmark')} onClick={() => remove(m)}>
              <IconClose width={17} height={17} />
            </button>
          </li>
        )
      })}
    </ul>
  )
}

export function NoteList({ view }: { view: MarksView }) {
  const { t } = useTranslation()
  const fmt = useFormats()
  const { marks, pageText, thumb } = view
  if (marks.notes.length === 0) return <Empty title={t('reader.book.toc.noNotes')} hint={t(thumb ? 'reader.marks.notesHintPages' : 'reader.marks.notesHint')} />
  return (
    <ul className="mk-list">
      {marks.notes.map((m) => {
        const page = pageText(m)
        return (
          <li key={m.id} className="mk-row">
            <button type="button" className="mk-go" onClick={() => view.onJump(m)}>
              {thumb && <span className="mk-thumb">{thumb(m)}</span>}
              <span className="mk-main">
                {m.quote && <span className="mk-row-quote">{m.quote}</span>}
                <span className="mk-row-text">{m.text}</span>
                <span className="mk-meta">{facts(page, fmt.percent(m), fmt.date(m))}</span>
              </span>
            </button>
            <button type="button" className="btn icon rd-ib mk-act" aria-label={t('reader.marks.openOne', { place: page })} title={t('reader.marks.openNote')} onClick={() => view.onOpenNote(m)}>
              <IconNote width={18} height={18} />
            </button>
          </li>
        )
      })}
    </ul>
  )
}

function Empty({ title, hint }: { title: string; hint: string }) {
  return (
    <div className="bk-empty">
      <p>{title}</p>
      <p className="mk-hint">{hint}</p>
    </div>
  )
}

/** The panel of a book without a table of contents (comics): only the two lists. */
export function MarksContent({ view, onClose }: { view: MarksView; onClose: () => void }) {
  const { t } = useTranslation()
  const [tab, setTab] = useState('bookmarks')
  return (
    <PanelFrame tabs={useMarkTabs(view.marks)} tab={tab} onTab={setTab} onClose={onClose} label={t('reader.marks.title')}>
      {tab === 'notes' ? <NoteList view={view} /> : <BookmarkList view={view} />}
    </PanelFrame>
  )
}
