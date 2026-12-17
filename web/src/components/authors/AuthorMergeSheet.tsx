import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useId, useMemo, useState, type CSSProperties } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'
import { errorText } from '../../pages/errors'
import { Sheet } from '../Sheet'
import { authorSearchQuery, authorsChanged, clothOf, displayName, duplicatesOfQuery, initials, libraryDuplicatesQuery, mergeAuthors, type AuthorBrief, type AuthorDetail } from './authors'

/** A small round portrait, or the initials on the author's cloth where there is none. */
function Dot({ a }: { a: AuthorBrief }) {
  return (
    <span className="au-dot" style={clothOf(a.name) as CSSProperties} aria-hidden="true">
      {a.portrait_url ? <img src={a.portrait_url} alt="" loading="lazy" decoding="async" /> : initials(displayName(a.name))}
    </span>
  )
}

function counts(a: AuthorBrief, t: ReturnType<typeof useTranslation>['t']): string {
  return [a.series_count > 0 && t('library.series', { count: a.series_count }), a.book_count > 0 && t('library.volumes', { count: a.book_count })].filter(Boolean).join(' · ')
}

/** One author in a list: portrait, name, what they have and where. */
function Row({ a, t }: { a: AuthorBrief; t: ReturnType<typeof useTranslation>['t'] }) {
  const where = a.libraries.map((l) => l.name).join(', ')
  return (
    <>
      <Dot a={a} />
      <span className="au-mtext">
        <b>{a.name}</b>
        <span className="muted small">{counts(a, t)}</span>
        {where && <span className="muted small">{where}</span>}
        {a.aliases.length > 0 && <span className="muted small">{t('authors.merge.alsoKnown', { names: a.aliases.join(', ') })}</span>}
      </span>
    </>
  )
}

/** The last step: which spelling stays as the name. The others become alternative spellings, so files that carry them still
 * lead to the one author after a rescan. */
function Confirm({ target, from, onBack, onDone }: { target: AuthorBrief; from: AuthorBrief[]; onBack: () => void; onDone: (id: number) => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const group = useId()
  const names = useMemo(() => [target.name, ...from.map((a) => a.name)].filter((n, i, all) => all.indexOf(n) === i), [target, from])
  const [name, setName] = useState(target.name)
  const run = useMutation({
    mutationFn: () => mergeAuthors(target.id, from.map((a) => a.id), name === target.name ? undefined : name),
    onSuccess: () => {
      authorsChanged(qc)
      onDone(target.id)
    },
  })
  const others = names.filter((n) => n !== name)
  return (
    <>
      <div className="sheet-sec">
        <h3 className="au-sub">{t('authors.merge.which')}</h3>
        <ul className="au-radios" role="radiogroup" aria-label={t('authors.merge.which')}>
          {names.map((n) => (
            <li key={n}>
              <label className={n === name ? 'on' : ''}>
                <input type="radio" name={group} checked={n === name} onChange={() => setName(n)} />
                <span>{n}</span>
              </label>
            </li>
          ))}
        </ul>
        <p className="muted small">{t('authors.merge.explain', { name, others: others.join(', ') })}</p>
        <p className="muted small">{t('authors.merge.files')}</p>
        {run.error && (
          <p className="error" role="alert">
            {errorText(t, run.error)}
          </p>
        )}
      </div>
      <div className="au-actions-row">
        <button type="button" className="btn" disabled={run.isPending} onClick={onBack}>
          {t('authors.merge.back')}
        </button>
        <button type="button" className="btn primary" disabled={run.isPending} onClick={() => run.mutate()}>
          {t('authors.merge.do', { count: from.length + 1 })}
        </button>
      </div>
    </>
  )
}

/** Librarians, on an author page: merge other authors into this one. Likely duplicates are listed first; any other author can be
 * found by name. Choose one or more, then confirm which spelling stays. */
export function AuthorMergeSheet({ author, onClose }: { author: AuthorDetail; onClose: () => void }) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const [text, setText] = useState('')
  const [picked, setPicked] = useState<AuthorBrief[]>([])
  const [confirm, setConfirm] = useState(false)
  const q = text.trim()
  const dups = useQuery(duplicatesOfQuery(author.id))
  const found = useQuery({ ...authorSearchQuery(q), enabled: q.length > 0 })
  const self: AuthorBrief = useMemo(
    () => ({ id: author.id, name: author.name, aliases: author.aliases, portrait_url: author.portrait_url, series_count: 0, book_count: 0, libraries: [] }),
    [author],
  )
  const toggle = (a: AuthorBrief) => setPicked((p) => (p.some((x) => x.id === a.id) ? p.filter((x) => x.id !== a.id) : [...p, a]))
  const list = (items: AuthorBrief[], withMatch: boolean) => (
    <ul className="au-mlist">
      {items.map((a) => (
        <li key={a.id}>
          <label className={picked.some((x) => x.id === a.id) ? 'on' : ''}>
            <input type="checkbox" checked={picked.some((x) => x.id === a.id)} onChange={() => toggle(a)} />
            <Row a={a} t={t} />
            {withMatch && a.match === 'similar' && <span className="chip au-weak">{t('authors.merge.similar')}</span>}
            {withMatch && a.match === 'initials' && <span className="chip au-weak">{t('authors.merge.initials')}</span>}
          </label>
        </li>
      ))}
    </ul>
  )
  const rest = (found.data ?? []).filter((a) => a.id !== author.id)
  const done = (id: number) => {
    onClose()
    navigate(`/author/${id}`, { replace: true })
  }
  return (
    <Sheet open title={t('authors.merge.title')} subtitle={author.name} onClose={onClose}>
      {confirm ? (
        <Confirm target={self} from={picked} onBack={() => setConfirm(false)} onDone={done} />
      ) : (
        <>
          <div className="sheet-sec">
            <h3 className="au-sub">{t('authors.merge.likely')}</h3>
            {dups.isError ? (
              <p className="error">{errorText(t, dups.error)}</p>
            ) : dups.data && dups.data.length > 0 ? (
              list(dups.data, true)
            ) : (
              <p className="muted small">{dups.isPending ? t('library.loading') : t('authors.merge.noneLikely')}</p>
            )}
          </div>
          <div className="sheet-sec">
            <h3 className="au-sub">{t('authors.merge.search')}</h3>
            <input type="search" className="au-search" value={text} onChange={(e) => setText(e.target.value)} placeholder={t('authors.merge.searchPlaceholder')} aria-label={t('authors.merge.search')} autoComplete="off" />
            {q && (found.isPending ? <p className="muted small">{t('library.loading')}</p> : rest.length === 0 ? <p className="muted small">{t('authors.merge.noResults')}</p> : list(rest, false))}
          </div>
          <div className="au-actions-row">
            <span className="muted small">{t('authors.merge.selected', { count: picked.length })}</span>
            <button type="button" className="btn primary" disabled={picked.length === 0} onClick={() => setConfirm(true)}>
              {t('actions.continue')}
            </button>
          </div>
        </>
      )}
    </Sheet>
  )
}

/** The authors of a library that may be listed twice: each group with a one-tap merge. */
export function DuplicatesSheet({ libraryId, onClose }: { libraryId: number; onClose: () => void }) {
  const { t } = useTranslation()
  const groups = useQuery(libraryDuplicatesQuery(libraryId, true))
  const [open, setOpen] = useState<AuthorBrief[] | null>(null)
  return (
    <Sheet open title={t('authors.dups.title')} subtitle={t('authors.dups.subtitle')} onClose={onClose}>
      {open ? (
        <Confirm target={open[0]} from={open.slice(1)} onBack={() => setOpen(null)} onDone={() => (setOpen(null), void groups.refetch())} />
      ) : groups.data && groups.data.length > 0 ? (
        groups.data.map((g) => (
          <div className="sheet-sec" key={g.authors.map((a) => a.id).join('-')}>
            <ul className="au-mlist ro">
              {g.authors.map((a) => (
                <li key={a.id}>
                  <div className="au-mrow">
                    <Row a={a} t={t} />
                  </div>
                </li>
              ))}
            </ul>
            <div className="au-actions-row">
              {!g.likely && <span className="muted small">{t('authors.dups.maybe')}</span>}
              <button type="button" className="btn primary" onClick={() => setOpen([...g.authors].sort((a, b) => b.book_count - a.book_count))}>
                {t('authors.dups.merge')}
              </button>
            </div>
          </div>
        ))
      ) : (
        <p className="muted">{groups.isPending ? t('library.loading') : groups.isError ? errorText(t, groups.error) : t('authors.dups.none')}</p>
      )}
    </Sheet>
  )
}
