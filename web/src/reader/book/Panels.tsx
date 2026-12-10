import { AnimatePresence, motion } from 'motion/react'
import { useEffect, useRef, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { segStyle } from '../../components/seg'
import { IconClose, IconSearch } from '../icons'
import type { FlatToc, SearchGroup } from './controller'
import { useBackClose } from '../../components/useBackClose'

const EASE = [0.2, 0.8, 0.2, 1] as const

type Tab = 'contents' | 'bookmarks' | 'notes'

/** Tabs and lists of the contents panel (side drawer on wide screens, sheet on phones). */
export function TocContent({ items, currentId, onSelect, onClose, open, totalPages }: { items: FlatToc[]; currentId: number | null; onSelect: (item: FlatToc) => void; onClose: () => void; open: boolean; totalPages?: number }) {
  const { t } = useTranslation()
  const [tab, setTab] = useState<Tab>('contents')
  const current = useRef<HTMLButtonElement>(null)
  const tabs: Tab[] = ['contents', 'bookmarks', 'notes']
  useEffect(() => {
    // Scroll the list itself; scrollIntoView would also scroll the reader behind a closed sheet.
    const el = current.current
    const list = el?.closest('.bk-drawer-body')
    if (open && el && list) list.scrollTop += el.getBoundingClientRect().top - list.getBoundingClientRect().top - list.clientHeight / 2
  }, [open, tab])
  return (
    <>
      <div className="bk-drawer-head">
        <div role="tablist" aria-label={t('reader.book.toc.title')} className="seg bk-tabs" style={segStyle(tabs.length, tabs.indexOf(tab))}>
          {tabs.map((k) => (
            <button key={k} role="tab" type="button" id={`bk-tab-${k}`} aria-selected={tab === k} aria-controls="bk-tabpanel" tabIndex={tab === k ? 0 : -1} onClick={() => setTab(k)}>
              {t(`reader.book.toc.${k}`)}
            </button>
          ))}
        </div>
        <button type="button" className="btn icon rd-ib" aria-label={t('reader.book.close')} onClick={onClose}>
          <IconClose />
        </button>
      </div>
      <div id="bk-tabpanel" role="tabpanel" aria-labelledby={`bk-tab-${tab}`} className="bk-drawer-body">
        {tab === 'contents' &&
          (items.length === 0 ? (
            <p className="bk-empty">{t('reader.book.toc.none')}</p>
          ) : (
            <ul className="bk-toc">
              {items.map((it, i) => (
                <li key={`${it.id}-${i}`}>
                  <button ref={it.id === currentId ? current : undefined} type="button" aria-current={it.id === currentId ? 'location' : undefined} style={{ paddingInlineStart: (totalPages !== undefined ? 15 : 16) + it.depth * 16 }} onClick={() => onSelect(it)}>
                    {totalPages !== undefined ? (
                      <>
                        <span className="bk-toc-n">{i + 1}</span>
                        <span className="bk-toc-t">{it.label || t('reader.book.toc.untitled')}</span>
                        <span className="bk-toc-p">{it.fraction >= 0 && totalPages > 0 ? Math.min(totalPages, Math.round(it.fraction * totalPages) + 1) : ''}</span>
                      </>
                    ) : (
                      it.label || t('reader.book.toc.untitled')
                    )}
                  </button>
                </li>
              ))}
            </ul>
          ))}
        {tab === 'bookmarks' && <p className="bk-empty">{t('reader.book.toc.noBookmarks')}</p>}
        {tab === 'notes' && <p className="bk-empty">{t('reader.book.toc.noNotes')}</p>}
      </div>
    </>
  )
}

/** Side drawer with the table of contents; bookmarks and notes are placeholders for now. */
export function TocDrawer({ open, onClose, items, currentId, onSelect }: { open: boolean; onClose: () => void; items: FlatToc[]; currentId: number | null; onSelect: (item: FlatToc) => void }) {
  const { t } = useTranslation()
  useBackClose(open, onClose)
  return (
    <AnimatePresence>
      {open && (
        <>
          <motion.div className="rd-dim" initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0 }} transition={{ duration: 0.2 }} onClick={onClose} aria-hidden="true" />
          <motion.aside className="rd-side left bk-drawer" role="dialog" aria-label={t('reader.book.toc.title')} initial={{ x: '-100%' }} animate={{ x: 0 }} exit={{ x: '-100%' }} transition={{ duration: 0.28, ease: EASE }}>
            <TocContent open={open} items={items} currentId={currentId} onSelect={onSelect} onClose={onClose} />
          </motion.aside>
        </>
      )}
    </AnimatePresence>
  )
}

/** Full-text search in a popover below the top bar. */
export function SearchPanel({
  open,
  onClose,
  run,
  onSelect,
  onClear,
}: {
  open: boolean
  onClose: () => void
  run: (query: string, onGroup: (g: SearchGroup) => void, onProgress: (p: number) => void) => Promise<void>
  onSelect: (cfi: string) => void
  onClear: () => void
}) {
  const { t } = useTranslation()
  useBackClose(open, onClose)
  const [query, setQuery] = useState('')
  const [groups, setGroups] = useState<SearchGroup[]>([])
  const [progress, setProgress] = useState<number | null>(null)
  const [done, setDone] = useState(false)
  const input = useRef<HTMLInputElement>(null)
  const token = useRef(0)

  useEffect(() => {
    if (open) input.current?.focus()
  }, [open])

  const submit = (e: FormEvent) => {
    e.preventDefault()
    const q = query.trim()
    if (!q) return
    const mine = ++token.current
    setGroups([])
    setDone(false)
    setProgress(0)
    void run(
      q,
      (g) => token.current === mine && setGroups((all) => [...all, g]),
      (p) => token.current === mine && setProgress(p),
    ).then(() => {
      if (token.current === mine) {
        setProgress(null)
        setDone(true)
      }
    })
  }
  const clear = () => {
    token.current++
    setQuery('')
    setGroups([])
    setProgress(null)
    setDone(false)
    onClear()
    input.current?.focus()
  }
  const total = groups.reduce((n, g) => n + g.hits.length, 0)

  return (
    <AnimatePresence>
      {open && (
        <motion.section
          className="bk-search"
          role="dialog"
          aria-label={t('reader.book.search.title')}
          initial={{ opacity: 0, y: -8, scale: 0.98 }}
          animate={{ opacity: 1, y: 0, scale: 1 }}
          exit={{ opacity: 0, y: -8, scale: 0.98 }}
          transition={{ duration: 0.2, ease: EASE }}
        >
          <form onSubmit={submit} className="bk-search-form" role="search">
            <IconSearch />
            <input ref={input} type="search" value={query} placeholder={t('reader.book.search.placeholder')} aria-label={t('reader.book.search.placeholder')} onChange={(e) => setQuery(e.target.value)} />
            {(query || groups.length > 0) && (
              <button type="button" className="btn icon rd-ib" aria-label={t('reader.book.search.clear')} onClick={clear}>
                <IconClose />
              </button>
            )}
            <button type="button" className="btn rd-ib" onClick={onClose}>
              {t('reader.book.close')}
            </button>
          </form>
          <div aria-live="polite" className="rd-hint bk-search-status">
            {progress !== null ? t('reader.book.search.searching', { percent: Math.round(progress * 100) }) : done ? t('reader.book.search.results', { count: total }) : ''}
          </div>
          <div className="bk-search-list">
            {groups.map((g) => (
              <section key={g.index}>
                <h3>{g.label || t('reader.book.toc.untitled')}</h3>
                <ul>
                  {g.hits.map((h) => (
                    <li key={h.cfi}>
                      <button type="button" onClick={() => onSelect(h.cfi)}>
                        <span>{h.excerpt.pre}</span>
                        <mark>{h.excerpt.match}</mark>
                        <span>{h.excerpt.post}</span>
                      </button>
                    </li>
                  ))}
                </ul>
              </section>
            ))}
          </div>
        </motion.section>
      )}
    </AnimatePresence>
  )
}
