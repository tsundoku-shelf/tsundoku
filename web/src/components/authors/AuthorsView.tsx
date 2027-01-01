import { useQuery } from '@tanstack/react-query'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { VirtualShelves, type ShelfSection, type ShelvesHandle } from '../shelf/VirtualShelves'
import { atLeast, useAuth } from '../../auth'
import { DuplicatesSheet } from './AuthorMergeSheet'
import { letterOf, libraryDuplicatesQuery, type AuthorSummary } from './authors'
import { authorEntry, tileMin } from './AuthorTile'

const keyOf = (a: AuthorSummary) => a.id
const noSize = () => 0
/** Height of the jump bar plus the gap under it: where a section head lands when a letter is chosen (what sticks above the bar is added on top). */
const BAR = 54

/**
 * The authors of a library on shelves, grouped by the first letter of the sort name, with a jump bar of letters that sticks
 * under the site header and the page head. Tiles stand on boards like the books do; the list is virtual, so thousands of authors cost the
 * same as a few.
 */
export function AuthorsView({ libraryId, authors, failed, restoreKey, top }: { libraryId?: number; authors?: AuthorSummary[]; failed: boolean; restoreKey: string; top: number }) {
  const { t } = useTranslation()
  const canEdit = atLeast(useAuth().data?.user?.role, 'librarian')
  const dups = useQuery(libraryDuplicatesQuery(libraryId ?? 0, libraryId !== undefined && canEdit && !!authors))
  const [review, setReview] = useState(false)
  const groupCount = dups.data?.reduce((n, g) => n + g.authors.length - 1, 0) ?? 0
  const handle = useRef<ShelvesHandle | null>(null)
  const bar = useRef<HTMLUListElement>(null)
  const [active, setActive] = useState('')
  // Keep the current letter in view in the bar (a single row that scrolls on phones).
  useEffect(() => {
    const ul = bar.current
    const el = ul?.querySelector<HTMLElement>('[aria-current="true"]')
    if (ul && el) ul.scrollTo({ left: el.offsetLeft - (ul.clientWidth - el.offsetWidth) / 2, behavior: 'smooth' })
  }, [active])
  const entry = useCallback((a: AuthorSummary) => authorEntry(a, t), [t])

  const groups = useMemo(() => {
    const by = new Map<string, AuthorSummary[]>()
    for (const a of authors ?? []) {
      const l = letterOf(a.sort_name)
      const list = by.get(l)
      if (list) list.push(a)
      else by.set(l, [a])
    }
    // A to Z, then everything else.
    return [...by.entries()].sort(([x], [y]) => (x === '#' ? 1 : y === '#' ? -1 : x.localeCompare(y)))
  }, [authors])

  const sections = useMemo<ShelfSection<AuthorSummary>[]>(() => {
    if (!authors) return [{ key: 'wait', items: undefined, note: failed ? <p className="error">{t('errors.network')}</p> : undefined }]
    if (authors.length === 0) return [{ key: 'none', items: [], note: <p className="muted">{t('authors.empty')}</p> }]
    return groups.map(([letter, items]) => ({
      key: letter,
      items,
      label: t('authors.group', { letter }),
      head: (
        <h2 className="au-letter" id={`au-${letter === '#' ? 'other' : letter}`}>
          <span className="au-letter-mark">{letter}</span>
          <span className="au-letter-count">{t('authors.count', { count: items.length })}</span>
        </h2>
      ),
    }))
  }, [authors, groups, failed, t])

  return (
    <div className="au-view">
      {groupCount > 0 && (
        <p className="au-dup-hint">
          <span>{t('authors.dups.hint', { count: groupCount })}</span>
          <button type="button" className="btn au-site" onClick={() => setReview(true)}>
            {t('authors.dups.review')}
          </button>
        </p>
      )}
      {review && libraryId !== undefined && <DuplicatesSheet libraryId={libraryId} onClose={() => setReview(false)} />}
      {groups.length > 1 && (
        <nav className="au-jump" aria-label={t('authors.jumpLabel')}>
          <ul ref={bar}>
            {groups.map(([letter]) => (
              <li key={letter}>
                <button type="button" aria-current={active === letter ? 'true' : undefined} onClick={() => handle.current?.scrollToSection(letter)} aria-label={t('authors.jump', { letter })}>
                  {letter}
                </button>
              </li>
            ))}
          </ul>
        </nav>
      )}
      <VirtualShelves sections={sections} size={noSize} keyOf={keyOf} entry={entry} restoreKey={restoreKey} tile={tileMin} handle={handle} onActive={setActive} scrollPad={top + BAR} />
    </div>
  )
}
