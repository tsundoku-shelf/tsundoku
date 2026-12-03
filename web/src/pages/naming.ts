import type { AuthorOrder, Library, MediaKind } from '../api'

/** Canonical token names of naming templates (internal/library/template.go), in the order the UI lists them. */
export const TOKEN_IDS = ['author', 'author_sort', 'series', 'number', 'title', 'year', 'publisher', 'language', 'isbn'] as const
const ALL_TOKEN_IDS = [...TOKEN_IDS, 'series_year'] as const
export type TokenId = (typeof ALL_TOKEN_IDS)[number]

/** Every kind offers every placeholder; a series year is empty where it is not known. */
export const tokensFor = (_kind: MediaKind): readonly TokenId[] => ALL_TOKEN_IDS

/** What a token chip inserts: the number is padded. */
export const insertion = (id: TokenId): string => (id === 'number' ? '{number:00}' : `{${id}}`)

/** The templates "standard" stands for, as a starting point for custom ones (same as library.DefaultTemplates). */
export function defaultTemplates(kind: MediaKind): [string, string] {
  switch (kind) {
    case 'manga':
      return ['{series}/{series} v{number:00}', '{title}/{title}']
    case 'comic':
      return ['{series} ({series_year})/{series} #{number:000} ({year})', '{title} ({year})/{title} ({year})']
    default:
      return ['{author}/{series}/{number:00} - {title}', '{author}/{title} ({year})']
  }
}

const TOKEN = /\{\s*([^{}:]+?)\s*(?::\s*(0+)\s*)?\}/g
const norm = (s: string) => s.trim().replace(/\s+/g, ' ').toLowerCase()

/** Canonical template to the text shown in the field: {author_sort} becomes {Autor sortiert} in German. */
export function toLocal(canonical: string, label: (id: TokenId) => string): string {
  const known = new Set<string>(ALL_TOKEN_IDS)
  return canonical.replace(TOKEN, (m, name: string, pad?: string) => (known.has(name) ? `{${label(name as TokenId)}${pad ? ':' + pad : ''}}` : m))
}

/** The text of the field to a canonical template; names it does not know stay (the server reports them). */
export function toCanonical(text: string, label: (id: TokenId) => string): string {
  const map = new Map<string, TokenId>()
  for (const id of ALL_TOKEN_IDS) {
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
  /** Books only. */
  author: AuthorOrder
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
    author: library?.naming_author === 'sorted' ? 'sorted' : 'natural',
  }
}

/** The request fields for a draft. Standard (or an empty field) is sent as "". */
export function filesBody(f: FilesDraft, label: Label, kind: MediaKind) {
  const custom = f.naming === 'custom'
  return {
    convert_pdf: f.convertPdf,
    originals_keep_days: Number(f.keep),
    naming_template: custom ? toCanonical(f.withSeries, label) : '',
    naming_template_noseries: custom ? toCanonical(f.noSeries, label) : '',
    ...(kind === 'book' ? { naming_author: f.author } : {}),
  }
}

