import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '../api/client'
import type { DupBook, DupFinding, DupList, Library } from '../api/libraries'
import { errorText } from '../lib/errors'
import { ShieldOkIcon } from './libraryIcons'
import { Sheet } from './Sheet'
import { TickIcon } from './icons'
import './duplicatecovers.css'

/** Refreshes everything that shows duplicate covers or the history after a cleanup. */
export function useRefresh() {
  const qc = useQueryClient()
  return () => {
    for (const key of ['dup-covers', 'book-dup', 'libraries', 'conversions', 'book-file']) void qc.invalidateQueries({ queryKey: [key] })
  }
}

/** Plain-language line about how long the original is kept. */
export function keepLine(t: ReturnType<typeof useTranslation>['t'], days: number) {
  return days === 0 ? t('organise.keep.now') : days < 0 ? t('organise.keep.forever') : t('organise.keep.days', { count: days })
}

/**
 * The candidate pictures of a finding side by side, read from the file. With `remove` the person
 * picks the one that stays; with `repoint` the old cover page and the current cover are only shown.
 */
function Candidates({ bookId, finding, keep, onKeep, disabled }: { bookId: number; finding: DupFinding; keep: number; onKeep: (i: number) => void; disabled: boolean }) {
  const { t } = useTranslation()
  const repoint = finding.action === 'repoint'
  return (
    <div className="dc-cands" role={repoint ? undefined : 'radiogroup'} aria-label={t('dupcover.keepLabel')}>
      {finding.pages.map((p, i) => {
        const label = repoint ? t(i === 0 ? 'dupcover.oldCover' : 'dupcover.currentCover') : t('dupcover.page', { page: p.page })
        const chosen = !repoint && keep === i
        return (
          <label key={i} className={`dc-cand${chosen ? ' on' : ''}${repoint ? ' static' : ''}`}>
            <span className="dc-thumb">
              <img src={`/api/v1/books/${bookId}/duplicate-cover/${i}/image`} alt="" loading="lazy" draggable={false} />
            </span>
            <span className="dc-cand-label">
              {!repoint && <input type="radio" name={`keep-${bookId}`} checked={chosen} disabled={disabled} onChange={() => onKeep(i)} />}
              <span>
                <b>{label}</b>
                {!repoint && <small>{chosen ? t('dupcover.keep') : t('dupcover.willGo')}</small>}
              </span>
            </span>
          </label>
        )
      })}
    </div>
  )
}

/** One book: what was found, the pictures, a choice which one stays and the button. */
export function DupRow({ bookId, title, sub, finding, managed, onRemoved }: { bookId: number; title?: string; sub?: string; finding: DupFinding; managed: boolean; onRemoved?: () => void }) {
  const { t } = useTranslation()
  const refresh = useRefresh()
  const [keep, setKeep] = useState(finding.keep)
  const [done, setDone] = useState(false)
  const remove = useMutation({
    mutationFn: () => api('POST', `/books/${bookId}/duplicate-cover/remove`, { keep }),
    onSuccess: () => {
      setDone(true)
      onRemoved?.()
    },
    onSettled: refresh,
  })
  const repoint = finding.action === 'repoint'
  const pages = finding.pages.map((p) => p.page).filter((n) => n > 0).join(', ')
  return (
    <li className={`dc-row${done ? ' done' : ''}`}>
      {(title || sub) && (
        <div className="dc-head">
          {title && <b className="dc-title">{title}</b>}
          {sub && <span className="dc-sub">{sub}</span>}
        </div>
      )}
      <p className="dc-note">
        <span className={`chip ${finding.level === 'same' ? 'accent' : 'warn'}`}>{t(`dupcover.level.${finding.level}`)}</span>
        {repoint ? t('dupcover.repointText') : t('dupcover.pagesText', { pages })}
      </p>
      <Candidates bookId={bookId} finding={finding} keep={repoint ? 1 : keep} onKeep={setKeep} disabled={done || remove.isPending} />
      {remove.isError && <p className="error">{errorText(t, remove.error)}</p>}
      {managed && (
        <div className="dc-actions">
          {done ? (
            <span className="dc-done">
              <TickIcon size={14} />
              {t('dupcover.removed')}
            </span>
          ) : (
            <button type="button" className="btn" disabled={remove.isPending} onClick={() => remove.mutate()}>
              {repoint ? t('dupcover.repoint') : t('dupcover.remove')}
            </button>
          )}
        </div>
      )}
    </li>
  )
}

const volume = (b: DupBook, t: ReturnType<typeof useTranslation>['t']) => [b.series_title, b.number !== null && t('conversions.volume', { n: b.number })].filter(Boolean).join(' · ')

/**
 * The list of a library: every flagged book with its pictures and a choice, then "remove the certain
 * ones" for the whole library. Cases where the pictures differ are never removed in bulk.
 */
export function DuplicateCoverSheet({ library, onClose }: { library: Library; onClose: () => void }) {
  const { t } = useTranslation()
  const refresh = useRefresh()
  const id = library.id
  const managed = library.mode === 'managed'
  const list = useQuery({
    queryKey: ['dup-covers', id],
    queryFn: () => api<DupList>('GET', `/libraries/${id}/duplicate-covers`),
    refetchInterval: (q) => (q.state.data?.status.running ? 1000 : false),
  })
  const all = useMutation({
    mutationFn: () => api('POST', `/libraries/${id}/duplicate-covers/remove`),
    onSettled: refresh,
  })
  const d = list.data
  const running = !!d?.status.running
  const keepDays = library.originals_keep_days ?? 30
  const sameCount = d?.counts.same ?? 0
  return (
    <Sheet
      open
      className="lb-sheet dc-sheet"
      title={t('dupcover.title', { name: library.name })}
      subtitle={t('dupcover.subtitle')}
      onClose={onClose}
      footer={
        <>
          {managed && sameCount > 0 && (
            <button type="button" className="btn" disabled={running || all.isPending} onClick={() => all.mutate()}>
              {running ? t('dupcover.running', { done: d!.status.done, total: d!.status.total }) : t('dupcover.removeSure', { count: sameCount })}
            </button>
          )}
          <button type="button" className="btn primary" onClick={onClose}>
            {t('actions.close')}
          </button>
        </>
      }
    >
      {managed && (
        <div className="lb-keep">
          <ShieldOkIcon />
          <div>
            {t('dupcover.safety')} {keepLine(t, keepDays)}
          </div>
        </div>
      )}
      {all.isError && <p className="error">{errorText(t, all.error)}</p>}
      {list.isError ? (
        <p className="error">{errorText(t, list.error)}</p>
      ) : !d ? (
        <p className="muted">{t('libraries.browse.loading')}</p>
      ) : d.items.length === 0 ? (
        <p className="muted">{t('dupcover.none')}</p>
      ) : (
        <ul className="dc-list">
          {d.items.map((b) => (
            <DupRow key={b.book_id} bookId={b.book_id} title={b.title} sub={volume(b, t)} finding={b.finding} managed={managed} />
          ))}
        </ul>
      )}
    </Sheet>
  )
}

/** For the edit sheet of one volume: the same row in a sheet of its own. */
export function DuplicateCoverBookSheet({ bookId, title, keepDays, managed, onClose }: { bookId: number; title: string; keepDays: number; managed: boolean; onClose: () => void }) {
  const { t } = useTranslation()
  const q = useQuery({ queryKey: ['book-dup', bookId], queryFn: () => api<{ finding: DupFinding | null; managed: boolean }>('GET', `/books/${bookId}/duplicate-cover`) })
  const finding = q.data?.finding
  return (
    <Sheet
      open
      stacked
      className="lb-sheet dc-sheet"
      title={t('dupcover.bookTitle')}
      subtitle={title}
      onClose={onClose}
      footer={
        <button type="button" className="btn primary" onClick={onClose}>
          {t('actions.close')}
        </button>
      }
    >
      {managed && (
        <div className="lb-keep">
          <ShieldOkIcon />
          <div>
            {t('dupcover.safety')} {keepLine(t, keepDays)}
          </div>
        </div>
      )}
      {q.isError ? <p className="error">{errorText(t, q.error)}</p> : finding ? <ul className="dc-list"><DupRow bookId={bookId} finding={finding} managed={managed} /></ul> : q.isSuccess ? <p className="muted">{t('dupcover.none')}</p> : null}
    </Sheet>
  )
}
