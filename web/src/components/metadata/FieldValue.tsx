import { useState, type CSSProperties } from 'react'
import { useTranslation } from 'react-i18next'
import { isEmptyValue, itemLabel } from './compareLogic'
import { defs } from './form'
import type { TargetType } from '../../api/metadata'
import './compare.css'

/** A text of which the first lines show; the toggle appears for texts that are likely to be longer. */
export function ClampText({ text, lines = 3 }: { text: string; lines?: number }) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const long = text.length > 140 || text.includes('\n')
  return (
    <>
      <div className={open ? 'clamp open' : 'clamp'} style={{ '--lines': lines } as CSSProperties}>{text}</div>
      {long && (
        <button type="button" className="more" aria-expanded={open} onClick={() => setOpen(!open)}>
          {open ? t('metadata.compare.less') : t('metadata.compare.more')}
        </button>
      )}
    </>
  )
}

/** Chips for the items of a list; `added` are drawn as additions ("+ item"). */
export function ItemChips({ items, added = [] }: { items: unknown[]; added?: unknown[] }) {
  return (
    <div className="vchips">
      {items.map((x, i) => <span key={`a${i}`} className="chip">{itemLabel(x)}</span>)}
      {added.map((x, i) => <span key={`b${i}`} className="chip add">+ {itemLabel(x)}</span>)}
    </div>
  )
}

/** A field value as the edit form shows it: texts, numbers, option labels, chips for lists; "empty" in muted italics. */
export function FieldValue({ type, field, value, clamp = true, lines = 3 }: { type: TargetType; field: string; value: unknown; clamp?: boolean; lines?: number }) {
  const { t } = useTranslation()
  if (isEmptyValue(value)) return <span className="val empty">{t('metadata.compare.empty')}</span>
  if (Array.isArray(value)) return <ItemChips items={value} />
  const kind = defs(type).find((d) => d.name === field)?.kind
  if (kind === 'select') return <span className="val">{t(`metadata.edit.option.${field}.${String(value)}`, { defaultValue: String(value) })}</span>
  if (kind === 'area' && clamp) return <span className="val"><ClampText text={String(value)} lines={lines} /></span>
  return <span className="val">{String(value)}</span>
}
