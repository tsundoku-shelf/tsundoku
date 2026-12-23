import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { Person, SearchProviderRef } from '../../api/metadata'
import { originLabel } from '../../api/metadata'
import { Select } from '../Select'
import { LockIcon, ResetIcon, SearchIcon } from '../icons'
import type { FieldDef, FormValue } from './form'

/** Where a value came from, as a small label. Providers show their name. */
export function Origin({ origin, providers, field }: { origin?: string; providers: SearchProviderRef[]; field?: string }) {
  const { t } = useTranslation()
  if (!origin) return null
  const kind = origin === 'file' || origin === 'nfo' || origin === 'manual' ? origin : 'provider'
  const label = originLabel(t, origin, providers)
  // Wikipedia texts are CC BY-SA: the summary says where it comes from.
  const attribution = origin === 'wikipedia' && field === 'summary' ? t('metadata.origin.wikipedia') : ''
  return (
    <span className={`origin origin-${kind}`} title={`${t('metadata.origin.title')}: ${attribution || label}`}>
      {attribution || label}
    </span>
  )
}

/** Marks a value a provider has just delivered; the title names the provider. */
export function FreshMark({ provider }: { provider: string }) {
  const { t } = useTranslation()
  return (
    <span className="fresh-mark" title={t('metadata.match.freshTitle', { provider })}>
      {t('metadata.match.fresh')}
    </span>
  )
}

/** One input of the edit form with its origin label, lock toggle and reset button. */
export function FieldRow({
  def,
  value,
  onChange,
  origin,
  providers,
  locked,
  onLock,
  onReset,
  resetting,
  error,
  roles,
  fresh,
  onSearch,
}: {
  def: FieldDef
  value: FormValue
  onChange: (v: FormValue) => void
  origin?: string
  providers: SearchProviderRef[]
  locked: boolean
  onLock: () => void
  onReset?: () => void
  resetting?: boolean
  error?: string
  roles: string[]
  /** Name of the provider that has just filled or changed this field. */
  fresh?: string
  /** Opens the search for this one field; absent for fields no provider can supply. */
  onSearch?: () => void
}) {
  const { t } = useTranslation()
  const id = useId()
  const label = t(`metadata.edit.field.${def.name}`)
  return (
    <div className={`fld${def.kind === 'area' || def.kind === 'authors' || def.kind === 'list' ? ' wide' : ''}${fresh ? ' fld-fresh' : ''}`}>
      <div className="fld-head">
        <label htmlFor={id} title={label}>{label}</label>
        <Origin origin={origin} providers={providers} field={def.name} />
        {fresh && <FreshMark provider={fresh} />}
        {locked && <span className="lock-note" title={t('metadata.edit.locked')}>{t('metadata.edit.locked')}</span>}
        <span className="fld-tools">
          {onSearch && (
            <button type="button" className="tool search" onClick={onSearch} aria-label={t('metadata.edit.searchField', { field: label })} title={t('metadata.edit.searchField', { field: label })}>
              <SearchIcon />
            </button>
          )}
          {onReset && (
            <button type="button" className="tool" onClick={onReset} disabled={resetting} aria-label={t('metadata.edit.reset', { field: label })} title={t('metadata.edit.resetHint')}>
              <ResetIcon />
            </button>
          )}
          <button
            type="button"
            className="tool"
            aria-pressed={locked}
            onClick={onLock}
            aria-label={t(locked ? 'metadata.edit.unlock' : 'metadata.edit.lock', { field: label })}
            title={t(locked ? 'metadata.edit.unlockHint' : 'metadata.edit.lockHint')}
          >
            <LockIcon open={!locked} />
          </button>
        </span>
      </div>
      <Control id={id} def={def} value={value} onChange={onChange} roles={roles} invalid={!!error} />
      {error && (
        <p className="error small" role="alert">
          {error}
        </p>
      )}
    </div>
  )
}

function Control({ id, def, value, onChange, roles, invalid }: { id: string; def: FieldDef; value: FormValue; onChange: (v: FormValue) => void; roles: string[]; invalid: boolean }) {
  const { t } = useTranslation()
  const aria = { 'aria-invalid': invalid || undefined }
  const placeholder = def.placeholder ? t(`metadata.edit.placeholder.${def.name}`) : undefined
  switch (def.kind) {
    case 'area':
      return <textarea id={id} rows={6} value={value as string} onChange={(e) => onChange(e.target.value)} {...aria} />
    case 'select':
      return (
        <Select
          id={id}
          size="form"
          value={value as string}
          onChange={onChange}
          aria-invalid={invalid}
          options={[{ value: '', label: t('metadata.edit.unset') }, ...(def.options ?? []).map((o) => ({ value: o, label: t(`metadata.edit.option.${def.name}.${o}`) }))]}
        />
      )
    case 'list':
      return <TagInput id={id} value={value as string[]} onChange={onChange} />
    case 'authors':
      return <Authors id={id} value={value as Person[]} onChange={onChange} roles={roles} />
    case 'int':
    case 'number':
      return <input id={id} inputMode={def.kind === 'int' ? 'numeric' : 'decimal'} value={value as string} onChange={(e) => onChange(e.target.value)} {...aria} />
    default:
      return <input id={id} value={value as string} placeholder={placeholder} onChange={(e) => onChange(e.target.value)} lang={def.name === 'language' ? 'en' : undefined} {...aria} />
  }
}

/** A list of short texts: Enter or a comma adds, the x removes. */
function TagInput({ id, value, onChange }: { id: string; value: string[]; onChange: (v: string[]) => void }) {
  const { t } = useTranslation()
  const [text, setText] = useState('')
  const add = (raw: string) => {
    const parts = raw.split(',').map((s) => s.trim()).filter(Boolean)
    const next = [...value]
    for (const p of parts) if (!next.some((v) => v.toLowerCase() === p.toLowerCase())) next.push(p)
    if (next.length !== value.length) onChange(next)
    setText('')
  }
  return (
    <div className="tag-input">
      {value.length > 0 && (
        <ul className="tag-list">
          {value.map((v) => (
            <li key={v} className="tag-chip">
              {v}
              <button type="button" aria-label={t('metadata.edit.removeEntry', { name: v })} onClick={() => onChange(value.filter((x) => x !== v))}>
                ×
              </button>
            </li>
          ))}
        </ul>
      )}
      <input
        id={id}
        value={text}
        placeholder={t('metadata.edit.addEntry')}
        onChange={(e) => (e.target.value.endsWith(',') ? add(e.target.value) : setText(e.target.value))}
        onKeyDown={(e) => {
          if (e.key === 'Enter') {
            e.preventDefault()
            add(text)
          } else if (e.key === 'Backspace' && text === '' && value.length > 0) onChange(value.slice(0, -1))
        }}
        onBlur={() => text.trim() && add(text)}
      />
    </div>
  )
}

function Authors({ id, value, onChange, roles }: { id: string; value: Person[]; onChange: (v: Person[]) => void; roles: string[] }) {
  const { t } = useTranslation()
  const set = (i: number, p: Partial<Person>) => onChange(value.map((x, j) => (j === i ? { ...x, ...p } : x)))
  return (
    <div className="authors" id={id}>
      {value.map((p, i) => (
        <div key={i} className="author-row">
          <input value={p.name} aria-label={t('metadata.edit.authorName')} onChange={(e) => set(i, { name: e.target.value })} />
          <Select
            size="form"
            className="author-role"
            value={p.role}
            aria-label={t('metadata.edit.authorRole')}
            onChange={(role) => set(i, { role })}
            options={(roles.includes(p.role) ? roles : [...roles, p.role]).map((r) => ({ value: r, label: t(`metadata.edit.role.${r}`, { defaultValue: r }) }))}
          />
          <button type="button" className="icon-btn" aria-label={t('metadata.edit.removeAuthor', { name: p.name })} onClick={() => onChange(value.filter((_, j) => j !== i))}>
            ×
          </button>
        </div>
      ))}
      <button type="button" onClick={() => onChange([...value, { name: '', role: 'author' }])}>
        {t('metadata.edit.addAuthor')}
      </button>
    </div>
  )
}
