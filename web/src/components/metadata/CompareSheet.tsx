import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '../../api/client'
import { applyProposal, base, bustCover, entryKey, proposalQuery, useEntry, type Candidate, type MatchReason, type MetadataEntry, type TargetType } from '../../api/metadata'
import { errorText } from '../../lib/errors'
import { Spinner } from '../busy'
import { InfoIcon, LockIcon } from '../icons'
import { segStyle } from '../seg'
import { Sheet } from '../Sheet'
import { Cover } from '../shelf/Cover'
import { StatusNote } from '../StatusNote'
import { addedItems, defaultChecked, defaultMode, isEmptyValue, LIST_FIELDS, sameValue, type ListMode } from './compareLogic'
import { Origin } from './FieldRow'
import { FieldValue, ItemChips } from './FieldValue'
import { defs } from './form'
import './compare.css'

const MARKS = { match: '✓', partial: '~', mismatch: '✗' } as const

const BackIcon = () => (
  <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d="M15 6l-6 6 6 6" /></svg>
)
const ArrowIcon = () => (
  <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d="M5 12h14M13 6l6 6-6 6" /></svg>
)

type Row = { field: string; cur: unknown; next: unknown; origin?: string; locked: boolean; same: boolean; list: boolean }

/**
 * Compare and take: per field the current value next to what the chosen hit offers, a checkbox for each.
 * Checked fields are written as the person's choice (and stay), unchecked differing ones are kept as they are, also on the next refresh.
 * Closing returns to the results of the search.
 */
export function CompareSheet({
  type,
  id,
  title,
  candidate,
  provider,
  onClose,
  onApplied,
  onUnlocked,
}: {
  type: TargetType
  id: number
  title: string
  candidate: Candidate
  /** Display name of the hit's provider. */
  provider: string
  /** Back to the results. */
  onClose: () => void
  /** The server took the fields and recorded the match. */
  onApplied: (entry: MetadataEntry) => void
  /** A lock was released from here. */
  onUnlocked?: (field: string) => void
}) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const entryQ = useEntry(type, id)
  const proposalQ = useQuery(proposalQuery(type, id, candidate.provider, candidate.external_id))
  const [view, setView] = useState<'diff' | 'all'>('diff')
  const [checks, setChecks] = useState<Record<string, boolean>>({})
  const [modes, setModes] = useState<Record<string, ListMode>>({})
  const entry = entryQ.data
  const proposal = proposalQ.data

  const apply = useMutation({
    mutationFn: (body: Parameters<typeof applyProposal>[2]) => applyProposal(type, id, body),
    onSuccess: (e, body) => {
      qc.setQueryData(entryKey(type, id), e)
      if (body.take.some((x) => x.field === 'cover')) bustCover(e.cover_url)
      onApplied(e)
    },
  })
  const unlock = useMutation({
    mutationFn: (field: string) => api<MetadataEntry>('PATCH', `${base(type, id)}/metadata`, { locked: { [field]: false } }),
    onSuccess: (e, field) => {
      qc.setQueryData(entryKey(type, id), e)
      onUnlocked?.(field)
    },
  })

  const header = (
    <button type="button" className="btn icon cmp-back" onClick={onClose} aria-label={t('metadata.compare.back')}>
      <BackIcon />
    </button>
  )
  const shell = (body: ReactNode, footer?: ReactNode) => (
    <Sheet open title={t('metadata.compare.title')} subtitle={t('metadata.compare.subtitle', { title, provider })} headerExtra={header} onClose={onClose} stacked className="cmp" footer={footer}>
      {body}
    </Sheet>
  )
  if (!entry || !proposal) {
    const error = entryQ.error ?? proposalQ.error
    return shell(
      error ? (
        <div className="cmp-state"><StatusNote kind="error">{errorText(t, error)}</StatusNote><button type="button" className="btn" onClick={onClose}>{t('metadata.compare.back')}</button></div>
      ) : (
        <p className="muted cmp-state" aria-busy><Spinner /> {t('metadata.compare.loading')}</p>
      ),
    )
  }

  const names = defs(type).map((d) => d.name).filter((n) => !entry.fields.length || entry.fields.includes(n))
  const label = (f: string) => (f === 'cover' ? t('metadata.edit.cover') : t(`metadata.edit.field.${f}`))
  const rows: Row[] = []
  const missing: string[] = []
  const hasCover = !!proposal.cover_url || !!candidate.cover_proxy
  for (const f of ['cover', ...names]) {
    const next = f === 'cover' ? (hasCover ? proposal.cover_url || candidate.cover_proxy : undefined) : proposal.values[f]
    if (isEmptyValue(next)) {
      missing.push(label(f))
      continue
    }
    const cur = f === 'cover' ? entry.cover_url : entry.values[f]
    rows.push({ field: f, cur, next, origin: entry.origins[f], locked: entry.locked.includes(f), same: f !== 'cover' && sameValue(cur, next), list: LIST_FIELDS.includes(f) })
  }
  const modeOf = (r: Row): ListMode => modes[r.field] ?? defaultMode(r.field, r.cur)
  const checkedOf = (r: Row) => !r.same && !r.locked && (checks[r.field] ?? defaultChecked(r.field === 'cover' ? (r.cur ? 'x' : '') : r.cur, r.origin))
  // The cover has no comparable value; an empty cover is "empty", any other counts as set.
  const differing = rows.filter((r) => !r.same)
  const same = rows.filter((r) => r.same)
  const selectable = differing.filter((r) => !r.locked)
  const count = differing.filter(checkedOf).length
  const shown = view === 'all' ? rows : differing

  const setAll = (pick: (r: Row) => boolean) => setChecks(Object.fromEntries(selectable.map((r) => [r.field, pick(r)])))

  const submit = () => {
    const take = differing.filter(checkedOf).map((r) => (r.list && modeOf(r) === 'add' ? { field: r.field, mode: 'add' as const } : { field: r.field }))
    // Locked fields stay out.
    const keep = selectable.filter((r) => !checkedOf(r)).map((r) => r.field)
    if (take.length + keep.length === 0 || apply.isPending) return
    apply.mutate({ provider: candidate.provider, external_id: candidate.external_id, take, keep, match: true })
  }

  const body = (
    <>
      <div className="hit">
        <Cover src={candidate.cover_proxy} title={candidate.title} />
        <div className="hit-txt">
          <strong>{candidate.title}</strong>
          <span className="muted">
            {[candidate.authors?.slice(0, 3).join(', '), candidate.year || null, provider].filter(Boolean).join(' · ')}
            {' · '}
            <span className="pct">{Math.round(candidate.score * 100)} %</span>
          </span>
          {!!candidate.reasons?.length && (
            <ul className="chips reasons" aria-label={t('metadata.cand.reasons')}>
              {candidate.reasons.map((r: MatchReason) => (
                <li key={r.signal} className={r.verdict === 'match' ? 'chip reason ok' : 'chip reason'} title={t('metadata.cand.reasonLabel', { signal: t(`metadata.cand.reason.${r.signal}`), verdict: t(`metadata.cand.verdict.${r.verdict}`) })}>
                  {t(`metadata.cand.reason.${r.signal}`)} {MARKS[r.verdict]}
                </li>
              ))}
            </ul>
          )}
        </div>
        <button type="button" className="btn other" onClick={onClose}>{t('metadata.compare.other')}</button>
      </div>
      <div className="cmp-bar">
        <div className="seg" style={segStyle(2, view === 'diff' ? 0 : 1)} role="group" aria-label={t('metadata.compare.view')}>
          <button type="button" className={view === 'diff' ? 'on' : undefined} aria-pressed={view === 'diff'} onClick={() => setView('diff')}>{t('metadata.compare.onlyDiff')}</button>
          <button type="button" className={view === 'all' ? 'on' : undefined} aria-pressed={view === 'all'} onClick={() => setView('all')}>{t('metadata.compare.allFields')}</button>
        </div>
        <span className="spacer" />
        <button type="button" className="btn" onClick={() => setAll((r) => isEmptyValue(r.cur))}>{t('metadata.compare.onlyEmpty')}</button>
        <button type="button" className="btn" onClick={() => setAll(() => true)}>{t('metadata.compare.selectAll')}</button>
        <button type="button" className="btn" onClick={() => setAll(() => false)}>{t('metadata.compare.selectNone')}</button>
      </div>
      <p className="cmp-hint">{t('metadata.compare.hint')}</p>
      <div className="cmp-table">
        <div className="h" />
        <div className="h">{t('metadata.compare.field')}</div>
        <div className="h">{t('metadata.compare.current')}</div>
        <div className="h" />
        <div className="h new">{t('metadata.compare.newFrom', { provider })}</div>
        {shown.map((r) => (
          <CompareRow
            key={r.field}
            type={type}
            row={r}
            label={label(r.field)}
            entry={entry}
            checked={checkedOf(r)}
            mode={modeOf(r)}
            onCheck={(v) => setChecks((c) => ({ ...c, [r.field]: v }))}
            onMode={(m) => setModes((x) => ({ ...x, [r.field]: m }))}
            onUnlock={() => unlock.mutate(r.field)}
            unlocking={unlock.isPending && unlock.variables === r.field}
            coverTitle={candidate.title}
            newCover={candidate.cover_proxy}
          />
        ))}
        {view === 'diff' && same.length > 0 && (
          <div className="same-row">
            <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="3" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d="M5 12l5 5 9-10" style={{ color: 'var(--ok)' }} /></svg>
            <span><b>{t('metadata.compare.same', { count: same.length })}</b> {same.map((r) => label(r.field)).join(', ')}</span>
            <button type="button" className="lnk" onClick={() => setView('all')}>{t('metadata.compare.show')}</button>
          </div>
        )}
        {missing.length > 0 && (
          <div className="na-row">
            <InfoIcon />
            <span>{t('metadata.compare.nothing', { provider, fields: missing.join(', ') })}</span>
          </div>
        )}
      </div>
      {apply.error && <StatusNote kind="error">{errorText(t, apply.error)}</StatusNote>}
    </>
  )
  const footer = (
    <>
      <span className="cmp-note"><InfoIcon />{t('metadata.compare.note')}</span>
      <button type="button" className="btn" onClick={onClose}>{t('actions.cancel')}</button>
      <button type="button" className="btn primary" disabled={apply.isPending || differing.length === 0 || (selectable.length === 0)} onClick={submit}>
        {apply.isPending && <Spinner />}
        {t('metadata.compare.apply')} <span className="n">{count}</span>
      </button>
    </>
  )
  return shell(body, footer)
}

function CompareRow({ type, row: r, label, entry, checked, mode, onCheck, onMode, onUnlock, unlocking, coverTitle, newCover }: {
  type: TargetType
  row: Row
  label: string
  entry: MetadataEntry
  checked: boolean
  mode: ListMode
  onCheck: (v: boolean) => void
  onMode: (m: ListMode) => void
  onUnlock: () => void
  unlocking: boolean
  coverTitle: string
  newCover?: string
}) {
  const { t } = useTranslation()
  const long = r.list || defs(type).find((d) => d.name === r.field)?.kind === 'area'
  const cls = ['cmp-row', long ? 'is-long' : '', checked ? 'on' : 'off', r.locked ? 'locked' : '', r.same ? 'equal' : ''].filter(Boolean).join(' ')
  const cur = r.cur as unknown[]
  const next = r.next as unknown[]
  let curCell: ReactNode
  let newCell: ReactNode
  if (r.field === 'cover') {
    curCell = r.cur ? <div className="cv"><Cover src={String(r.cur)} title={coverTitle} /></div> : <span className="val empty">{t('metadata.compare.empty')}</span>
    newCell = <div className="cv"><Cover src={newCover} title={coverTitle} /></div>
  } else if (r.list) {
    curCell = <FieldValue type={type} field={r.field} value={r.cur} />
    const add = mode === 'add' && !isEmptyValue(cur)
    newCell = <ItemChips items={add ? cur : next} added={add ? addedItems(cur, next) : []} />
  } else {
    curCell = <FieldValue type={type} field={r.field} value={r.cur} />
    newCell = <FieldValue type={type} field={r.field} value={r.next} />
  }
  return (
    <div className={cls}>
      <div className="c-chk">
        <input type="checkbox" className="chk" checked={checked} disabled={r.locked || r.same} onChange={(e) => onCheck(e.target.checked)} aria-label={t('metadata.compare.takeField', { field: label })} />
      </div>
      <div className="c-name">
        <span>{label}</span>
        <Origin origin={r.origin} providers={entry.search_providers} field={r.field} />
      </div>
      <div className="c-cur" data-l={t('metadata.compare.current')}>{curCell}</div>
      <div className="c-arrow" aria-hidden="true"><ArrowIcon /></div>
      <div className="c-new" data-l={t('metadata.compare.new')}>
        {newCell}
        {r.same && <div className="lockline">{t('metadata.compare.equal')}</div>}
        {r.locked && (
          <div className="lockline">
            <LockIcon />
            {t('metadata.compare.locked')} ·
            <button type="button" className="lnk" disabled={unlocking} onClick={onUnlock}>{t('metadata.compare.unlock')}</button>
          </div>
        )}
        {r.list && !r.locked && !r.same && !isEmptyValue(cur) && (
          <div className="listmode">
            {t('metadata.compare.list')}
            <div className="seg" style={segStyle(2, mode === 'replace' ? 0 : 1)} role="group" aria-label={t('metadata.compare.list')}>
              <button type="button" className={mode === 'replace' ? 'on' : undefined} aria-pressed={mode === 'replace'} onClick={() => onMode('replace')}>{t('metadata.compare.replace')}</button>
              <button type="button" className={mode === 'add' ? 'on' : undefined} aria-pressed={mode === 'add'} onClick={() => onMode('add')}>{t('metadata.compare.add')}</button>
            </div>
          </div>
        )}
      </div>
    </div>
  )
}
