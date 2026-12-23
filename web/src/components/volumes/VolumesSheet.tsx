import { useEffect, useId, useRef, useState, type RefObject } from 'react'
import { useTranslation } from 'react-i18next'
import { isReleaseDate, type VolumeEditRow, type VolumeSaveRow, type VolumesEdit, type VolumesSave, type VolumeValues } from '../../api/volumes'
import { ActionMenu } from '../ActionMenu'
import { PencilIcon, PlusIcon, ResetIcon } from '../icons'
import { Sheet } from '../Sheet'
import './volumes.css'

/** A row of the draft: what the form shows, with the values as last saved to tell what changed. */
interface Row {
  key: string
  number: string
  title: string
  author: string
  release: string
  /** The volume is on the shelf: edits change the book's own metadata (`book`). */
  book: VolumeEditRow['owned']
  /** What the providers say; null for hand-added volumes and volumes on the shelf. */
  provider: VolumeValues | null
  /** The providers that gave the values. */
  sources: string[]
  /** The server calls it an extra volume (a fraction, or beyond the total of a finished series). */
  extra: boolean
  hidden: boolean
  /** Added by hand (not listed by a provider). */
  added: boolean
  /** Added in this session, not saved yet. */
  isNew: boolean
  /** Removed in this session; kept so the change can be counted. */
  deleted: boolean
  /** Values as last saved; fields that differ are unsaved changes. */
  saved: { number: string; title: string; author: string; release: string; hidden: boolean }
}

const TODAY = new Date().toISOString().slice(0, 10)
type Status = 'owned' | 'missing' | 'announced' | 'special'
const FIELDS = ['number', 'title', 'author', 'release'] as const

const num = (s: string) => parseFloat(s.trim().replace(',', '.'))
const numberText = (n: number) => String(n)

function toRow(r: VolumeEditRow): Row {
  const number = numberText(r.number)
  if (r.owned) {
    const values = { title: r.owned.title, author: r.owned.authors.join(', '), release: r.owned.release_date }
    return { key: `n${number}`, number, ...values, book: r.owned, provider: null, sources: [], extra: false, hidden: false, added: false, isNew: false, deleted: false, saved: { number, ...values, hidden: false } }
  }
  const p = r.provider
  const hasProvider = p.sources.length > 0 || !!p.title || !!p.release_date
  const values = { title: r.manual.title || p.title, author: r.manual.author || p.author, release: r.manual.release_date || p.release_date }
  return {
    key: `n${number}`,
    number,
    ...values,
    book: null,
    provider: r.added && !hasProvider ? null : { title: p.title, author: p.author, release_date: p.release_date },
    sources: p.sources,
    extra: r.status === 'extra',
    hidden: r.hidden,
    added: r.added,
    isNew: false,
    deleted: false,
    saved: { number, ...values, hidden: r.hidden },
  }
}

function statusOf(r: Row, today: string): Status {
  if (r.book) return 'owned'
  const n = num(r.number)
  if (r.extra || (Number.isFinite(n) && !Number.isInteger(n))) return 'special'
  if (r.release.trim() > today.slice(0, r.release.trim().length || 10)) return 'announced'
  return 'missing'
}

/** Edited by hand: a provider volume whose values differ from the provider's. */
const isEdited = (r: Row) => !!r.provider && (r.title !== r.provider.title || r.author !== r.provider.author || r.release !== r.provider.release_date)
const isManual = (r: Row) => (r.book ? r.book.edited : isEdited(r) || (r.added && !r.provider))

/** What is wrong with the draft, if anything: the first problem found. */
function problemOf(rows: Row[], count: string): string | null {
  const live = rows.filter((r) => !r.deleted)
  const seen = new Set<number>()
  for (const r of live) {
    const n = num(r.number)
    if (!Number.isFinite(n) || n <= 0 || n > 10000) return 'number'
    if (seen.has(n)) return 'duplicate'
    seen.add(n)
    if (r.release.trim() !== '' && !isReleaseDate(r.release.trim())) return 'date'
  }
  if (count.trim() !== '' && !/^\d{1,5}$/.test(count.trim())) return 'count'
  return null
}

function BookIcon() {
  return (
    <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d="M4 5a2 2 0 0 1 2-2h13v16H6a2 2 0 0 0-2 2z" />
      <path d="M4 19V5" />
    </svg>
  )
}
function EyeOffIcon() {
  return (
    <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d="M3 3l18 18M10.6 6.1A9.8 9.8 0 0 1 12 6c5 0 8.5 4 9.5 6a14 14 0 0 1-2.6 3.4M6.5 7.6C4.4 9 3 11 2.5 12c1 2 4.5 6 9.5 6 1.3 0 2.5-.3 3.5-.8M9.9 9.9a3 3 0 0 0 4.2 4.2" />
    </svg>
  )
}
function TrashSmall() {
  return (
    <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d="M4 7h16M10 11v6M14 11v6M6 7l1 13h10l1-13M9 7V4h6v3" />
    </svg>
  )
}

/**
 * Editor for the volume list of a series: the volume count and, per volume, number, title, author and
 * release date. Values entered here are manual: they win over providers and survive metadata runs.
 * Volumes on the shelf are edited in the book itself. Only librarians and admins get here.
 */
export function VolumesSheet({
  seriesTitle,
  seriesAuthor,
  data,
  loading,
  error,
  saving,
  saveError,
  onClose,
  onSave,
  today = TODAY,
}: {
  seriesTitle: string
  /** Shown as placeholder where a volume has no author of its own. */
  seriesAuthor: string
  data: VolumesEdit | undefined
  loading: boolean
  error?: string
  saving: boolean
  saveError?: string
  onClose: () => void
  onSave: (body: VolumesSave) => void
  today?: string
}) {
  const { t } = useTranslation()
  const guard = useRef<() => boolean>(() => true)
  return (
    <Sheet open title={t('volumes.title')} subtitle={seriesTitle} className="volumes-sheet" onClose={() => guard.current() && onClose()}>
      {loading && (
        <p className="muted" aria-busy>
          {t('library.loading')}
        </p>
      )}
      {error && <p className="error">{error}</p>}
      {data && <VolumesForm data={data} seriesAuthor={seriesAuthor} saving={saving} saveError={saveError} guardRef={guard} today={today} onSave={onSave} />}
    </Sheet>
  )
}

function VolumesForm({ data, seriesAuthor, saving, saveError, guardRef, today, onSave }: { data: VolumesEdit; seriesAuthor: string; saving: boolean; saveError?: string; guardRef: RefObject<() => boolean>; today: string; onSave: (body: VolumesSave) => void }) {
  const { t } = useTranslation()
  const [count, setCount] = useState(data.total > 0 ? String(data.total) : '')
  const [resetTotal, setResetTotal] = useState(false)
  const [rows, setRows] = useState<Row[]>(() => data.rows.map(toRow))
  const countId = useId()
  const savedCount = data.total > 0 ? String(data.total) : ''

  const patch = (key: string, p: Partial<Row>) => setRows((rs) => rs.map((r) => (r.key === key ? { ...r, ...p } : r)))
  const restore = (r: Row) => r.provider && patch(r.key, { title: r.provider.title, author: r.provider.author, release: r.provider.release_date })

  const visible = rows.filter((r) => !r.deleted && !r.hidden)
  const hidden = rows.filter((r) => !r.deleted && r.hidden)
  const countNum = parseInt(count, 10)

  const blank = (key: string, number: string): Row => ({ key, number, title: '', author: '', release: '', book: null, provider: null, sources: [], extra: false, hidden: false, added: true, isNew: true, deleted: false, saved: { number, title: '', author: '', release: '', hidden: false } })
  const nextNumber = () => {
    const ints = rows.filter((r) => !r.deleted).map((r) => num(r.number)).filter((n) => Number.isInteger(n))
    return String((ints.length ? Math.max(...ints) : 0) + 1)
  }
  const add = () => setRows((rs) => [...rs, blank(`new-${Date.now()}-${rs.length}`, nextNumber())])
  const missingNumbers = () => {
    if (!Number.isFinite(countNum)) return []
    const have = new Set(rows.filter((r) => !r.deleted).map((r) => num(r.number)))
    return Array.from({ length: Math.min(Math.max(0, countNum), 1000) }, (_, i) => i + 1).filter((n) => !have.has(n))
  }
  const fill = () => {
    const stamp = Date.now()
    setRows((rs) => [...rs, ...missingNumbers().map((n) => blank(`new-${stamp}-${n}`, String(n)))].sort((a, b) => num(a.number) - num(b.number)))
  }
  const remove = (r: Row) => (r.isNew ? setRows((rs) => rs.filter((x) => x.key !== r.key)) : patch(r.key, { deleted: true }))

  const fieldChanges = (r: Row) => (r.deleted || r.isNew ? 0 : FIELDS.filter((f) => r[f] !== r.saved[f]).length)
  const countChanged = resetTotal || count !== savedCount
  const changes = (countChanged ? 1 : 0) + rows.reduce((n, r) => n + (r.isNew ? (r.deleted ? 0 : 1) : r.deleted ? 1 : fieldChanges(r) + (r.hidden !== r.saved.hidden ? 1 : 0)), 0)
  const dirty = changes > 0
  const problem = problemOf(rows, count)

  /** The body of the save: only what changed. Provider values that were not edited are sent as empty overrides. */
  const body = (): VolumesSave => {
    const out: VolumesSave = { volumes: [], removed: [] }
    if (resetTotal) out.reset_total = true
    else if (count !== savedCount) out.total = count.trim() === '' ? null : parseInt(count, 10)
    for (const r of rows) {
      const savedNumber = num(r.saved.number)
      if (r.deleted) {
        if (!r.isNew) out.removed.push(savedNumber)
        continue
      }
      const changed = r.isNew || r.hidden !== r.saved.hidden || FIELDS.some((f) => r[f] !== r.saved[f])
      if (!changed) continue
      const n = num(r.number)
      const base = { title: r.title.trim(), author: r.author.trim(), release_date: r.release.trim() }
      if (r.book) {
        const row: VolumeSaveRow = { number: savedNumber, ...base, hidden: false, added: false, book_id: r.book.id }
        if (n !== savedNumber) row.new_number = n
        out.volumes.push(row)
        continue
      }
      if (!r.isNew && r.added && n !== savedNumber) out.removed.push(savedNumber) // an added volume got another number
      const p = r.provider
      // The provider's value is not an override: only what differs from it is stored.
      out.volumes.push({
        number: n,
        title: p && base.title === p.title ? '' : base.title,
        author: p && base.author === p.author ? '' : base.author,
        release_date: p && base.release_date === p.release_date ? '' : base.release_date,
        hidden: r.hidden,
        added: r.added,
      })
    }
    return out
  }

  const discard = () => {
    setCount(savedCount)
    setResetTotal(false)
    setRows(data.rows.map(toRow))
  }
  const save = () => {
    if (!saving && !problem) onSave(body())
  }
  // The sheet's own close button and Escape ask before throwing away what was typed.
  useEffect(() => {
    guardRef.current = () => !dirty || window.confirm(t('metadata.edit.discard'))
    return () => {
      guardRef.current = () => true
    }
  })

  const pt = data.provider_total
  const manualTotal = data.total_manual || data.total_locked
  const showCountReset = !resetTotal && (manualTotal || count !== savedCount || (!!pt && count !== String(pt.value)))
  const resetCount = () => {
    if (manualTotal) {
      setResetTotal(true)
      setCount(pt ? String(pt.value) : savedCount)
    } else setCount(savedCount)
  }
  const countHint = resetTotal ? t('volumes.countResetPending') : pt ? t('volumes.countHint', { count: pt.value, provider: pt.provider }) : manualTotal ? t('volumes.countManual') : null
  const problemText = problem && t(`volumes.problem.${problem}`)

  return (
    <>
      <fieldset className="edit-group vol-series">
        <legend>{t('volumes.group.series')}</legend>
        <div className="fld vol-count">
          <div className="fld-head">
            <label htmlFor={countId}>{t('volumes.count')}</label>
            <span className="fld-tools">
              {showCountReset && (
                <button type="button" className="tool" onClick={resetCount} aria-label={t('volumes.countReset')} title={t('volumes.countReset')}>
                  <ResetIcon />
                </button>
              )}
            </span>
          </div>
          <input
            id={countId}
            type="number"
            inputMode="numeric"
            min={0}
            max={10000}
            value={count}
            data-dirty={countChanged ? 'true' : undefined}
            aria-invalid={problem === 'count' ? true : undefined}
            onChange={(e) => {
              setCount(e.target.value)
              setResetTotal(false)
            }}
          />
          {countHint && <p className="small muted vol-hint">{countHint}</p>}
        </div>
        <p className="small muted vol-note">{t('volumes.note')}</p>
      </fieldset>

      <fieldset className="edit-group vol-list">
        <legend>{t('volumes.group.list')}</legend>
        <div className="vol-table" role="table" aria-label={t('volumes.group.list')}>
          <div className="vol-row vol-head" role="row" aria-hidden="true">
            <span className="a-num">{t('volumes.col.number')}</span>
            <span className="a-title">{t('volumes.col.title')}</span>
            <span className="a-author">{t('volumes.col.author')}</span>
            <span className="a-release">{t('volumes.col.release')}</span>
            <span className="a-status">{t('volumes.col.status')}</span>
            <span className="a-origin">{t('volumes.col.origin')}</span>
            <span className="a-menu" />
          </div>
          {visible.length === 0 && <p className="muted vol-empty">{t('volumes.empty')}</p>}
          {visible.map((r) => (
            <VolumeRow key={r.key} row={r} seriesAuthor={seriesAuthor || data.series_author} today={today} onChange={(p) => patch(r.key, p)} onRestore={() => restore(r)} onHide={() => patch(r.key, { hidden: true })} onRemove={() => remove(r)} />
          ))}
        </div>
        <div className="vol-adders">
          <button type="button" className="btn" onClick={add}>
            <PlusIcon /> {t('volumes.add')}
          </button>
          <button type="button" className="btn" onClick={fill} disabled={missingNumbers().length === 0} title={t('volumes.fillToHint')}>
            <PlusIcon /> {t('volumes.fillTo', { count: Number.isFinite(countNum) ? countNum : '…' })}
          </button>
        </div>
      </fieldset>

      {hidden.length > 0 && (
        <details className="vol-hidden">
          <summary>
            <span className="vol-chev" aria-hidden="true" />
            {t('volumes.hidden', { count: hidden.length })}
          </summary>
          <p className="small muted">{t('volumes.hiddenHint')}</p>
          <ul>
            {hidden.map((r) => (
              <li key={r.key}>
                <span className="vol-hidden-text">
                  <strong>{t('volumes.volumeN', { number: r.number })}</strong>
                  <span className="muted">
                    {r.title || '—'} · {r.sources.join(' · ') || '—'}
                  </span>
                </span>
                <button type="button" className="btn" onClick={() => patch(r.key, { hidden: false })}>
                  {t('volumes.unhide')}
                </button>
              </li>
            ))}
          </ul>
        </details>
      )}

      <div className="sheet-foot-slot vol-foot">
        {(problemText || saveError) && (
          <span className="error vol-error" role="alert">
            {problemText || saveError}
          </span>
        )}
        {dirty && !problemText && !saveError && (
          <span className="foot-dirty" role="status">
            <span className="foot-dot" aria-hidden="true" />
            {t('metadata.edit.changes', { count: changes })}
          </span>
        )}
        <button type="button" className="btn" onClick={discard} disabled={!dirty || saving}>
          {t('volumes.discard')}
        </button>
        <button type="button" className="btn primary" onClick={save} disabled={!dirty || saving || !!problem}>
          {t('volumes.save')}
        </button>
      </div>
    </>
  )
}

function VolumeRow({ row: r, seriesAuthor, today, onChange, onRestore, onHide, onRemove }: { row: Row; seriesAuthor: string; today: string; onChange: (p: Partial<Row>) => void; onRestore: () => void; onHide: () => void; onRemove: () => void }) {
  const { t } = useTranslation()
  const id = useId()
  const status = statusOf(r, today)
  const edited = isEdited(r)
  const manual = isManual(r) || edited
  const hint = r.book ? t('volumes.ownedHint') : undefined
  const dirty = (f: (typeof FIELDS)[number]) => (r.isNew || r[f] !== r.saved[f] ? 'true' : undefined)
  const chip = { owned: 'chip ok', missing: 'chip warn', announced: 'chip accent', special: 'chip' }[status]
  const canHide = !r.book && !r.added
  const canRemove = !r.book && r.added
  const numberFree = !!r.book || r.added
  const badDate = r.release.trim() !== '' && !isReleaseDate(r.release.trim())
  return (
    <div className={`vol-row${r.book ? ' owned' : ''}${manual ? ' manual' : ''}`} role="row" title={hint}>
      <div className="vol-cell a-num">
        <label className="vol-lbl" htmlFor={`${id}n`}>{t('volumes.numberShort')}</label>
        <input id={`${id}n`} className="vol-in-num" inputMode="decimal" value={r.number} readOnly={!numberFree} data-dirty={dirty('number')} onChange={(e) => onChange({ number: e.target.value })} />
      </div>
      <div className="vol-cell a-title">
        <label className="vol-lbl" htmlFor={`${id}t`}>{t('volumes.col.title')}</label>
        <input id={`${id}t`} value={r.title} maxLength={500} data-dirty={dirty('title')} onChange={(e) => onChange({ title: e.target.value })} />
      </div>
      <div className="vol-cell a-author">
        <label className="vol-lbl" htmlFor={`${id}a`}>{t('volumes.col.author')}</label>
        <input id={`${id}a`} value={r.author} maxLength={400} placeholder={seriesAuthor} data-dirty={dirty('author')} onChange={(e) => onChange({ author: e.target.value })} />
      </div>
      <div className="vol-cell a-release">
        <label className="vol-lbl" htmlFor={`${id}r`}>{t('volumes.col.release')}</label>
        <input id={`${id}r`} value={r.release} placeholder={t('volumes.releasePlaceholder')} inputMode="numeric" aria-invalid={badDate ? true : undefined} data-dirty={dirty('release')} onChange={(e) => onChange({ release: e.target.value })} />
      </div>
      <div className="vol-cell a-status">
        <span className={chip}>
          {status === 'owned' && <BookIcon />}
          {t(`volumes.status.${status}`)}
        </span>
      </div>
      <div className="vol-cell a-origin">
        {manual ? (
          <span className="origin origin-manual vol-badge">
            <PencilIcon />
            {t('volumes.manual')}
          </span>
        ) : (
          <span className="vol-src muted">{r.book ? t('volumes.file') : r.sources.join(' · ') || '—'}</span>
        )}
        {edited && (
          <button type="button" className="tool vol-restore" onClick={onRestore} aria-label={t('volumes.restore')} title={t('volumes.restore')}>
            <ResetIcon />
          </button>
        )}
      </div>
      <div className="vol-cell a-menu">
        {(canHide || canRemove) && (
          <ActionMenu label={t('volumes.rowMenu', { number: r.number || '?' })}>
            {canHide && (
              <button type="button" role="menuitem" className="menuitem" onClick={onHide}>
                <EyeOffIcon />
                {t('volumes.hide')}
              </button>
            )}
            {canRemove && (
              <button type="button" role="menuitem" className="menuitem bad" onClick={onRemove}>
                <TrashSmall />
                {t('volumes.remove')}
              </button>
            )}
          </ActionMenu>
        )}
      </div>
    </div>
  )
}
