import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ActionMenu } from '../ActionMenu'
import { PencilIcon, PlusIcon, ResetIcon } from '../icons'
import { Sheet } from '../Sheet'
import './volumes.css'

/** What a provider delivered for a volume; manual edits are compared against it. */
export interface ProviderValues {
  title: string
  author: string
  release: string
}

export interface VolumeRow {
  id: string
  number: string
  title: string
  author: string
  release: string
  /** The volume is on the shelf: edits change the book's own metadata. */
  owned: boolean
  /** Provider name, shown as the origin when nothing was edited by hand. */
  sourceLabel?: string
  /** Set for provider volumes; hand-added volumes have none. */
  provider?: ProviderValues
  /** Hidden provider volumes are listed in their own section. */
  hidden?: boolean
  /** Added in this session, not saved yet. */
  added?: boolean
  /** Removed in this session; kept so the change can be counted. */
  deleted?: boolean
  /** Values as last saved; fields that differ are unsaved changes. */
  saved: { number: string; title: string; author: string; release: string; hidden: boolean }
}

export interface VolumesData {
  count: number
  /** What the providers say; the reset button appears while `count` differs. */
  providerCount: { value: number; provider: string }
  savedCount: number
  rows: VolumeRow[]
}

export type VolumesDraft = Pick<VolumesData, 'count' | 'rows'>

const TODAY = new Date().toISOString().slice(0, 10)
type Status = 'owned' | 'missing' | 'announced' | 'special'
const FIELDS = ['number', 'title', 'author', 'release'] as const

const num = (s: string) => parseFloat(s.replace(',', '.'))

function statusOf(r: VolumeRow, today: string): Status {
  if (r.owned) return 'owned'
  const n = num(r.number)
  if (Number.isFinite(n) && !Number.isInteger(n)) return 'special'
  if (r.release.trim() > today.slice(0, r.release.trim().length || 10)) return 'announced'
  return 'missing'
}

/** Edited by hand: a provider volume whose values differ from the provider's. */
const isEdited = (r: VolumeRow) => !!r.provider && (['title', 'author', 'release'] as const).some((f) => r[f] !== r.provider![f])
const isHandAdded = (r: VolumeRow) => !r.provider && !r.owned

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
 * The sheet keeps a draft; `onSave` gets it when the user confirms.
 */
export function VolumesSheet({
  open,
  seriesTitle,
  seriesAuthor,
  data,
  onClose,
  onSave,
  today = TODAY,
}: {
  open: boolean
  seriesTitle: string
  /** Shown as placeholder where a volume has no author of its own. */
  seriesAuthor: string
  data: VolumesData
  onClose: () => void
  onSave: (draft: VolumesDraft) => void
  today?: string
}) {
  const { t } = useTranslation()
  const [count, setCount] = useState(String(data.count))
  const [rows, setRows] = useState<VolumeRow[]>(data.rows)
  const countId = useId()

  const patch = (id: string, p: Partial<VolumeRow>) => setRows((rs) => rs.map((r) => (r.id === id ? { ...r, ...p } : r)))
  const restore = (r: VolumeRow) => r.provider && patch(r.id, { title: r.provider.title, author: r.provider.author, release: r.provider.release })

  const visible = rows.filter((r) => !r.deleted && !r.hidden)
  const hidden = rows.filter((r) => !r.deleted && r.hidden)
  const countNum = parseInt(count, 10)

  const nextNumber = () => {
    const ints = rows.filter((r) => !r.deleted).map((r) => num(r.number)).filter((n) => Number.isInteger(n))
    return String((ints.length ? Math.max(...ints) : 0) + 1)
  }
  const add = () => {
    const number = nextNumber()
    setRows((rs) => [...rs, { id: `new-${Date.now()}-${rs.length}`, number, title: '', author: '', release: '', owned: false, added: true, saved: { number, title: '', author: '', release: '', hidden: false } }])
  }
  const missingNumbers = () => {
    if (!Number.isFinite(countNum)) return []
    const have = new Set(rows.filter((r) => !r.deleted).map((r) => num(r.number)))
    return Array.from({ length: Math.max(0, countNum) }, (_, i) => i + 1).filter((n) => !have.has(n))
  }
  const fill = () => {
    const stamp = Date.now()
    setRows((rs) => [...rs, ...missingNumbers().map((n) => ({ id: `new-${stamp}-${n}`, number: String(n), title: '', author: '', release: '', owned: false, added: true, saved: { number: String(n), title: '', author: '', release: '', hidden: false } }))].sort((a, b) => num(a.number) - num(b.number)))
  }
  const remove = (r: VolumeRow) => (r.added ? setRows((rs) => rs.filter((x) => x.id !== r.id)) : patch(r.id, { deleted: true }))

  const fieldChanges = (r: VolumeRow) => (r.deleted || r.added ? 0 : FIELDS.filter((f) => r[f] !== r.saved[f]).length)
  const changes =
    (count !== String(data.savedCount) ? 1 : 0) +
    rows.reduce((n, r) => n + (r.added ? (r.deleted ? 0 : 1) : r.deleted ? 1 : fieldChanges(r) + (!!r.hidden !== r.saved.hidden ? 1 : 0)), 0)
  const dirty = changes > 0

  const discard = () => {
    setCount(String(data.savedCount))
    setRows(data.rows.filter((r) => !r.added).map((r) => ({ ...r, ...r.saved, deleted: false })))
  }
  const save = () => onSave({ count: Number.isFinite(countNum) ? countNum : data.savedCount, rows })
  const close = () => {
    if (!dirty || window.confirm(t('metadata.edit.discard'))) onClose()
  }

  const providerDiffers = count !== String(data.providerCount.value)

  return (
    <Sheet open={open} title={t('volumes.title')} subtitle={seriesTitle} className="volumes-sheet" onClose={close}>
      <fieldset className="edit-group vol-series">
        <legend>{t('volumes.group.series')}</legend>
        <div className="fld vol-count">
          <div className="fld-head">
            <label htmlFor={countId}>{t('volumes.count')}</label>
            <span className="fld-tools">
              {providerDiffers && (
                <button type="button" className="tool" onClick={() => setCount(String(data.providerCount.value))} aria-label={t('volumes.countReset')} title={t('volumes.countReset')}>
                  <ResetIcon />
                </button>
              )}
            </span>
          </div>
          <input id={countId} type="number" inputMode="numeric" min={0} value={count} onChange={(e) => setCount(e.target.value)} />
          <p className="small muted vol-hint">{t('volumes.countHint', { count: data.providerCount.value, provider: data.providerCount.provider })}</p>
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
            <Row key={r.id} row={r} seriesAuthor={seriesAuthor} today={today} onChange={(p) => patch(r.id, p)} onRestore={() => restore(r)} onHide={() => patch(r.id, { hidden: true })} onRemove={() => remove(r)} />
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
              <li key={r.id}>
                <span className="vol-hidden-text">
                  <strong>{t('volumes.volumeN', { number: r.number })}</strong>
                  <span className="muted">{r.title || '—'} · {r.sourceLabel}</span>
                </span>
                <button type="button" className="btn" onClick={() => patch(r.id, { hidden: false })}>
                  {t('volumes.unhide')}
                </button>
              </li>
            ))}
          </ul>
        </details>
      )}

      <div className="sheet-foot-slot vol-foot">
        {dirty && (
          <span className="foot-dirty" role="status">
            <span className="foot-dot" aria-hidden="true" />
            {t('metadata.edit.changes', { count: changes })}
          </span>
        )}
        <button type="button" className="btn" onClick={discard} disabled={!dirty}>
          {t('volumes.discard')}
        </button>
        <button type="button" className="btn primary" onClick={save} disabled={!dirty}>
          {t('volumes.save')}
        </button>
      </div>
    </Sheet>
  )
}

function Row({ row: r, seriesAuthor, today, onChange, onRestore, onHide, onRemove }: { row: VolumeRow; seriesAuthor: string; today: string; onChange: (p: Partial<VolumeRow>) => void; onRestore: () => void; onHide: () => void; onRemove: () => void }) {
  const { t } = useTranslation()
  const id = useId()
  const status = statusOf(r, today)
  const edited = isEdited(r)
  const manual = edited || isHandAdded(r)
  const hint = r.owned ? t('volumes.ownedHint') : undefined
  const dirty = (f: (typeof FIELDS)[number]) => (r.added || r[f] !== r.saved[f] ? 'true' : undefined)
  const chip = { owned: 'chip ok', missing: 'chip warn', announced: 'chip accent', special: 'chip' }[status]
  const canHide = !r.owned && !!r.provider
  const canRemove = !r.owned && !r.provider
  return (
    <div className={`vol-row${r.owned ? ' owned' : ''}${manual ? ' manual' : ''}`} role="row" title={hint}>
      <div className="vol-cell a-num">
        <label className="vol-lbl" htmlFor={`${id}n`}>{t('volumes.numberShort')}</label>
        <input id={`${id}n`} className="vol-in-num" inputMode="decimal" value={r.number} data-dirty={dirty('number')} onChange={(e) => onChange({ number: e.target.value })} />
      </div>
      <div className="vol-cell a-title">
        <label className="vol-lbl" htmlFor={`${id}t`}>{t('volumes.col.title')}</label>
        <input id={`${id}t`} value={r.title} data-dirty={dirty('title')} onChange={(e) => onChange({ title: e.target.value })} />
      </div>
      <div className="vol-cell a-author">
        <label className="vol-lbl" htmlFor={`${id}a`}>{t('volumes.col.author')}</label>
        <input id={`${id}a`} value={r.author} placeholder={seriesAuthor} data-dirty={dirty('author')} onChange={(e) => onChange({ author: e.target.value })} />
      </div>
      <div className="vol-cell a-release">
        <label className="vol-lbl" htmlFor={`${id}r`}>{t('volumes.col.release')}</label>
        <input id={`${id}r`} value={r.release} placeholder={t('volumes.releasePlaceholder')} inputMode="numeric" data-dirty={dirty('release')} onChange={(e) => onChange({ release: e.target.value })} />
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
          <span className="vol-src muted">{r.owned ? t('volumes.file') : r.sourceLabel}</span>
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
