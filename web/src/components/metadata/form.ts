import type { TFunction } from 'i18next'
import type { MetadataEntry, Person, TargetType } from '../../metadata'

export type FormValue = string | string[] | Person[]
export type Form = Record<string, FormValue>

export type Kind = 'text' | 'area' | 'int' | 'number' | 'select' | 'list' | 'authors'
export type FieldDef = { name: string; kind: Kind; options?: string[]; max?: number; /** Show metadata.edit.placeholder.<name> in the empty input. */ placeholder?: boolean }
export type Group = { id: string; fields: FieldDef[] }

const STATUS = ['ongoing', 'ended', 'hiatus', 'cancelled']
const DIRECTION = ['ltr', 'rtl', 'vertical']

export const GROUPS: Record<TargetType, Group[]> = {
  series: [
    {
      id: 'titles',
      fields: [
        { name: 'title', kind: 'text', max: 500 },
        { name: 'sort_title', kind: 'text', max: 500 },
        { name: 'original_title', kind: 'text', max: 500 },
        { name: 'alt_titles', kind: 'list' },
      ],
    },
    {
      id: 'about',
      fields: [
        { name: 'summary', kind: 'area', max: 20000 },
        { name: 'authors', kind: 'authors' },
        { name: 'publisher', kind: 'text', max: 200 },
        { name: 'year', kind: 'int' },
        { name: 'language', kind: 'text', max: 12, placeholder: true },
        { name: 'status', kind: 'select', options: STATUS },
        { name: 'total_volumes', kind: 'int' },
        { name: 'age_rating', kind: 'text', max: 40 },
        { name: 'reading_direction', kind: 'select', options: DIRECTION },
      ],
    },
    {
      id: 'tags',
      fields: [
        { name: 'genres', kind: 'list' },
        { name: 'tags', kind: 'list' },
      ],
    },
  ],
  book: [
    {
      id: 'titles',
      fields: [
        { name: 'title', kind: 'text', max: 500 },
        { name: 'number', kind: 'number' },
      ],
    },
    {
      id: 'about',
      fields: [
        { name: 'summary', kind: 'area', max: 20000 },
        { name: 'authors', kind: 'authors' },
        { name: 'publisher', kind: 'text', max: 200 },
        { name: 'release_date', kind: 'text', max: 10, placeholder: true },
        { name: 'year', kind: 'int' },
        { name: 'language', kind: 'text', max: 12, placeholder: true },
        { name: 'age_rating', kind: 'text', max: 40 },
      ],
    },
    {
      id: 'edition',
      fields: [
        { name: 'isbn', kind: 'text', max: 20 },
        { name: 'page_count', kind: 'int' },
      ],
    },
  ],
}

export const defs = (type: TargetType) => GROUPS[type].flatMap((g) => g.fields)

/** The values of an entry as form state: numbers become strings so empty inputs are possible. */
export function toForm(type: TargetType, e: MetadataEntry): Form {
  const form: Form = {}
  for (const d of defs(type)) {
    const v = e.values[d.name]
    if (d.kind === 'int' || d.kind === 'number') form[d.name] = v ? String(v) : ''
    else if (d.kind === 'list') form[d.name] = [...((v as string[] | undefined) ?? [])]
    else if (d.kind === 'authors') form[d.name] = ((v as Person[] | undefined) ?? []).map((p) => ({ ...p }))
    else form[d.name] = (v as string | undefined) ?? ''
  }
  return form
}

/** The JSON value the API expects for a form value. */
export function toApi(d: FieldDef, v: FormValue): unknown {
  switch (d.kind) {
    case 'int':
      return v === '' ? 0 : Number(v)
    case 'number':
      return v === '' ? null : Number(v)
    case 'authors':
      return (v as Person[]).filter((p) => p.name.trim() !== '')
    default:
      return v
  }
}

const same = (a: FormValue, b: FormValue) => JSON.stringify(a) === JSON.stringify(b)

/** The fields whose value differs from the base, as an API patch. */
export function diff(type: TargetType, base: Form, form: Form) {
  const patch: Record<string, unknown> = {}
  for (const d of defs(type)) {
    if (!same(base[d.name], form[d.name])) patch[d.name] = toApi(d, form[d.name])
  }
  return patch
}

const LANGUAGE = /^[a-z]{2,3}(-[a-zA-Z0-9]{2,8})?$/
const DATE = /^\d{4}(-\d{2}(-\d{2})?)?$/

/**
 * Client-side checks with the same rules as the server; returns a message per field. Only fields in
 * `only` are checked when it is given: a value that was already stored (read from a file, say) must
 * not stop other edits from being saved.
 */
export function validate(type: TargetType, form: Form, t: TFunction, only?: string[]): Record<string, string> {
  const err: Record<string, string> = {}
  const e = (name: string, key: string, opts: { min?: number; max?: number } = {}) => {
    err[name] = t(`metadata.edit.error.${key}`, opts)
  }
  const str = (name: string) => (form[name] as string | undefined) ?? ''
  if (str('title').trim() === '') e('title', 'required')
  const range = (name: string, min: number, max: number, int = true) => {
    const v = str(name).trim()
    if (v === '') return
    const n = Number(v)
    if (!Number.isFinite(n) || (int && !Number.isInteger(n))) e(name, int ? 'integer' : 'number')
    else if (n < min || n > max) e(name, 'range', { min, max })
  }
  range('year', 1000, 2200)
  if (type === 'series') range('total_volumes', 0, 10000)
  else {
    range('page_count', 0, 100000)
    range('number', 0, 100000, false)
  }
  const lang = str('language').trim().toLowerCase()
  if (lang !== '' && !LANGUAGE.test(lang)) e('language', 'language')
  if (type === 'book') {
    const date = str('release_date').trim()
    if (date !== '' && !DATE.test(date)) e('release_date', 'date')
    const isbn = str('isbn').trim()
    if (isbn !== '' && !/^[0-9Xx -]{10,17}$/.test(isbn)) e('isbn', 'isbn')
  }
  for (const d of defs(type)) {
    if (d.max && typeof form[d.name] === 'string' && (form[d.name] as string).length > d.max) e(d.name, 'long', { max: d.max })
  }
  if (only) for (const name of Object.keys(err)) if (!only.includes(name)) delete err[name]
  return err
}

/** What the entry looks like once a patch has been saved, shown before the server answers. */
export function applyPatch(entry: MetadataEntry, patch: Record<string, unknown>, locked: string[]): MetadataEntry {
  const values = { ...entry.values }
  const origins = { ...entry.origins }
  for (const [k, v] of Object.entries(patch)) {
    if (k === 'locked') continue
    values[k] = v
    const empty = v === '' || v === 0 || v === null || (Array.isArray(v) && v.length === 0)
    if (empty) delete origins[k]
    else origins[k] = 'manual'
  }
  return { ...entry, values, origins, locked }
}
