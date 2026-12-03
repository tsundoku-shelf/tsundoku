import type { Library, MediaKind } from '../api'

/** Canonical token names of naming templates (internal/library/template.go), in the order the UI lists them. */
export const TOKEN_IDS = ['author', 'author_sort', 'series', 'number', 'title', 'year', 'publisher', 'language', 'isbn'] as const
const COMIC_TOKEN_IDS = [...TOKEN_IDS, 'series_year'] as const
export type TokenId = (typeof COMIC_TOKEN_IDS)[number]

export const tokensFor = (kind: MediaKind): readonly TokenId[] => (kind === 'comic' ? COMIC_TOKEN_IDS : TOKEN_IDS)

/** What a token chip inserts: the number is padded. */
export const insertion = (id: TokenId): string => (id === 'number' ? '{number:00}' : `{${id}}`)

/** The templates "standard" stands for, as a starting point for custom ones (same as library.DefaultTemplates). */
export function defaultTemplates(kind: MediaKind): [string, string] {
  switch (kind) {
    case 'manga':
      return ['{series}/{series} v{number:00}', '{title}/{title} v{number:00}']
    case 'comic':
      return ['{series} ({series_year})/{series} #{number:000} ({year})', '{title} ({year})/{title} #{number:000} ({year})']
    default:
      return ['{author}/{series}/{number:00} - {title}', '{author}/{title} ({year})']
  }
}

const TOKEN = /\{\s*([^{}:]+?)\s*(?::\s*(0+)\s*)?\}/g
const norm = (s: string) => s.trim().replace(/\s+/g, ' ').toLowerCase()

/** Canonical template to the text shown in the field: {author_sort} becomes {Autor sortiert} in German. */
export function toLocal(canonical: string, label: (id: TokenId) => string): string {
  const known = new Set<string>(COMIC_TOKEN_IDS)
  return canonical.replace(TOKEN, (m, name: string, pad?: string) => (known.has(name) ? `{${label(name as TokenId)}${pad ? ':' + pad : ''}}` : m))
}

/** The text of the field to a canonical template; names it does not know stay (the server reports them). */
export function toCanonical(text: string, label: (id: TokenId) => string): string {
  const map = new Map<string, TokenId>()
  for (const id of COMIC_TOKEN_IDS) {
    map.set(id, id)
    map.set(norm(label(id)), id)
  }
  return text.trim().replace(TOKEN, (m, name: string, pad?: string) => {
    const id = map.get(norm(name))
    return id ? `{${id}${pad ? ':' + pad : ''}}` : m
  })
}

/** The conversion and naming settings of a managed library, as edited in the library sheet. */
type Label = (id: TokenId) => string

export type FilesDraft = {
  convertPdf: boolean
  /** originals_keep_days as a string, for the Select. */
  keep: string
  naming: 'std' | 'custom'
  /** Templates as shown in the fields: with localized token names. */
  withSeries: string
  noSeries: string
}



/** Draft for a library (or the defaults of a new one). */
export function initialFiles(library: Library | null, kind: MediaKind, label: Label): FilesDraft {
  const [dw, dn] = defaultTemplates(kind)
  const custom = !!(library?.naming_template || library?.naming_template_noseries)
  return {
    convertPdf: library?.convert_pdf ?? false,
    keep: String(library?.originals_keep_days ?? 30),
    naming: custom ? 'custom' : 'std',
    withSeries: toLocal(library?.naming_template || dw, label),
    noSeries: toLocal(library?.naming_template_noseries || dn, label),
  }
}

/** The request fields for a draft. Standard (or an empty field) is sent as "". */
export function filesBody(f: FilesDraft, label: Label) {
  const custom = f.naming === 'custom'
  return {
    convert_pdf: f.convertPdf,
    originals_keep_days: Number(f.keep),
    naming_template: custom ? toCanonical(f.withSeries, label) : '',
    naming_template_noseries: custom ? toCanonical(f.noSeries, label) : '',
  }
}

