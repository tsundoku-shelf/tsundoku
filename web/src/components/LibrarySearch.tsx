import { keepPreviousData, useInfiniteQuery } from '@tanstack/react-query'
import { motion } from 'motion/react'
import { useCallback, useEffect, useMemo, useRef, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'
import { api, type Paged } from '../api/client'
import type { Book, Series } from '../api/books'
import type { Library } from '../api/libraries'
import { fitItem, itemKey, itemSize, libraryEntry, volumeEntry, type LibraryItem } from './shelf/entries'
import { Shelves } from './shelf/Shelf'
import type { ShelfEntry } from './shelf/Shelf'
import { useLoadMore } from './useLoadMore'
import { LoadError } from './LoadError'

const PAGE = 30

type SearchResult = { series: Paged<Series>; books: Paged<Book> }

function Svg({ d, size = 18 }: { d: string; size?: number }) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d={d} />
    </svg>
  )
}

/** The search field of the page head. Esc clears it (then leaves it), "/" focuses it from anywhere but other fields. */
export function SearchField({ text, onChange, onClear, placeholder }: { text: string; onChange: (v: string) => void; onClear: () => void; placeholder: string }) {
  const { t } = useTranslation()
  const input = useRef<HTMLInputElement>(null)

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== '/' || e.ctrlKey || e.metaKey || e.altKey || e.defaultPrevented) return
      const el = e.target as HTMLElement | null
      if (el && (el.isContentEditable || /^(input|textarea|select)$/i.test(el.tagName))) return
      e.preventDefault()
      input.current?.focus()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])

  return (
    <div className="lib-search" role="search">
      <label className="lib-field">
        <Svg d="M11 4.5a6.5 6.5 0 1 0 0 13 6.5 6.5 0 1 0 0-13zM16 16l4.5 4.5" />
        <input
          ref={input}
          type="search"
          value={text}
          placeholder={placeholder}
          aria-label={t('search.label')}
          aria-keyshortcuts="/"
          maxLength={200}
          enterKeyHint="search"
          autoComplete="off"
          spellCheck={false}
          onChange={(e) => onChange(e.target.value)}
          onKeyDown={(e) => {
            if (e.key !== 'Escape') return
            e.preventDefault()
            if (text) onClear()
            else input.current?.blur()
          }}
        />
        {text ? (
          <button type="button" className="lib-clear" aria-label={t('search.clear')} onClick={() => { onClear(); input.current?.focus() }}>
            <Svg d="M6 6l12 12M18 6L6 18" size={14} />
          </button>
        ) : (
          <kbd className="lib-kbd" aria-hidden="true">/</kbd>
        )}
      </label>
    </div>
  )
}

/** Swaps the normal view and the results with a short fade (opacity only; the shelves never fly in). */
export function Fade({ id, children }: { id: string; children: ReactNode }) {
  return (
    <motion.div key={id} initial={{ opacity: 0 }} animate={{ opacity: 1 }} transition={{ duration: 0.16, ease: 'easeOut' }}>
      {children}
    </motion.div>
  )
}

/** Results of a search as two sets of shelves: series bundles and volumes. `library` scopes it to one library,
 * `kind` to one media type. */
export function SearchResults({ q, library, kind }: { q: string; library?: number; kind?: Library['kind'] }) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const query = useInfiniteQuery({
    queryKey: ['search', q, library ?? null, kind ?? null],
    initialPageParam: 0,
    queryFn: ({ pageParam }) => {
      const p = new URLSearchParams({ q, limit: String(PAGE), offset: String(pageParam) })
      if (library) p.set('library', String(library))
      if (kind) p.set('kind', kind)
      return api<SearchResult>('GET', `/search?${p}`)
    },
    getNextPageParam: (last, pages) => {
      const next = pages.length * PAGE
      return next < Math.max(last.series.total, last.books.total) ? next : undefined
    },
    placeholderData: keepPreviousData,
  })

  const series = useMemo(() => query.data?.pages.flatMap((p) => p.series.items.map((s): LibraryItem => ({ type: 'series', series: s }))) ?? [], [query.data])
  const books = useMemo(() => query.data?.pages.flatMap((p) => p.books.items) ?? [], [query.data])
  const last = query.data?.pages[query.data.pages.length - 1]
  const { hasNextPage, isFetchingNextPage, fetchNextPage } = query
  const sentinel = useLoadMore(() => void fetchNextPage(), !!hasNextPage && !isFetchingNextPage && !query.isPlaceholderData)

  const seriesEntry = useCallback(
    (it: LibraryItem): ShelfEntry => ({
      ...libraryEntry(it, t, (id) => navigate(`/series/${id}`), false),
      below: it.type === 'series' ? <Caption text={it.series.title} /> : undefined,
    }),
    [t, navigate],
  )
  // A volume of a series opens its detail on the series page, a standalone book its own page; never the reader.
  const bookEntry = useCallback(
    (b: Book): ShelfEntry => {
      const base =
        b.series_id === null
          ? libraryEntry({ type: 'book', book: b }, t, () => {}, false)
          : volumeEntry(b, t, undefined, { pathname: `/series/${b.series_id}`, search: `?band=${b.id}` }, false, undefined, false)
      return { ...base, below: <Caption text={b.series_title ?? b.title} full={b.series_title ? `${b.series_title} · ${b.title}` : b.title} /> }
    },
    [t],
  )
  const bookSize = useCallback((b: Book, compact: boolean) => itemSize({ type: 'book', book: b }, compact), [])

  if (query.isError) return <LoadError onRetry={() => void query.refetch()} />
  if (!query.data) return <div className="shelf-skeleton" aria-busy />

  const empty = (last?.series.total ?? 0) === 0 && (last?.books.total ?? 0) === 0
  return (
    <div className={`search-results${query.isPlaceholderData ? ' is-stale' : ''}`} aria-busy={query.isPlaceholderData}>
      <div role="status" className="sr-only">
        {query.isPlaceholderData ? '' : t('search.summary', { series: last?.series.total ?? 0, books: last?.books.total ?? 0 })}
      </div>
      {empty ? (
        <p className="muted search-empty">{t('search.none', { q })}</p>
      ) : (
        <>
          {series.length > 0 && (
            <section aria-labelledby="search-series">
              <div className="section-head">
                <h2 id="search-series" className="label">{t('search.series')}</h2>
                <span className="meta">{last?.series.total}</span>
              </div>
              <Shelves label={t('search.series')} items={series} size={itemSize} fit={fitItem} keyOf={itemKey} entry={seriesEntry} />
            </section>
          )}
          {books.length > 0 && (
            <section aria-labelledby="search-books">
              <div className="section-head">
                <h2 id="search-books" className="label">{t('search.books')}</h2>
                <span className="meta">{last?.books.total}</span>
              </div>
              <Shelves label={t('search.books')} items={books} size={bookSize} keyOf={(b) => b.id} entry={bookEntry} />
            </section>
          )}
        </>
      )}
      <div ref={sentinel} className="sentinel" aria-hidden="true" />
      {isFetchingNextPage && <p className="muted" aria-busy>{t('library.loading')}</p>}
    </div>
  )
}

/** One line of title under a cover; the full text is on hover. */
function Caption({ text, full }: { text: string; full?: string }) {
  return (
    <span className="result-caption" title={full ?? text}>
      {text}
    </span>
  )
}
