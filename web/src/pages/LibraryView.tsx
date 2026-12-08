import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { useCallback, useEffect, useMemo, useRef } from 'react'
import { useTranslation } from 'react-i18next'
import { Navigate, useNavigate, useParams } from 'react-router'
import { useAuth, atLeast } from '../auth'
import { api, type Book, type Library, type Paged, type Series } from '../api'
import { MetadataRefresh } from '../components/MetadataRefresh'
import { ReviewLink } from '../components/ReviewLink'
import { itemKey, itemSize, libraryEntry, type LibraryItem } from '../components/shelf/entries'
import { Shelves } from '../components/shelf/Shelf'
import { Fade, SearchField, SearchResults } from '../components/LibrarySearch'
import { useLibrarySearch } from '../components/useLibrarySearch'
import { useLoadMore } from '../components/useLoadMore'
import { BackButton } from './BackButton'

const PAGE = 40
type Param = { phase: 'series' | 'books'; offset: number }

/** One library: all series bundles, then the standalone volumes, wrapped onto shelves. Loads on demand. */
export default function LibraryView() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const id = Number(useParams().id)
  const canRefresh = atLeast(useAuth().data?.user?.role, 'librarian')
  const libs = useQuery({ queryKey: ['libraries'], queryFn: () => api<Library[]>('GET', '/libraries') })
  const lib = libs.data?.find((l) => l.id === id)
  const search = useLibrarySearch()

  const q = useInfiniteQuery({
    queryKey: ['library', id, 'items'],
    initialPageParam: { phase: 'series', offset: 0 } as Param,
    queryFn: async ({ pageParam }) => {
      if (pageParam.phase === 'series') {
        const r = await api<Paged<Series>>('GET', `/libraries/${id}/series?limit=${PAGE}&offset=${pageParam.offset}`)
        return { ...r, param: pageParam, items: r.items.map((series): LibraryItem => ({ type: 'series', series })) }
      }
      const r = await api<Paged<Book>>('GET', `/libraries/${id}/books?standalone=1&limit=${PAGE}&offset=${pageParam.offset}`)
      return { ...r, param: pageParam, items: r.items.map((book): LibraryItem => ({ type: 'book', book })) }
    },
    getNextPageParam: (last): Param | undefined => {
      const end = last.param.offset + last.items.length
      if (last.items.length > 0 && end < last.total) return { phase: last.param.phase, offset: end }
      return last.param.phase === 'series' ? { phase: 'books', offset: 0 } : undefined
    },
  })

  // Offset paging shifts when a scan adds or removes entries between two pages: a row can then come twice (the
  // duplicate is dropped here) or be skipped (see the refetch below).
  const items = useMemo(() => {
    const seen = new Set<string>()
    return (q.data?.pages.flatMap((p) => p.items) ?? []).filter((it) => {
      const k = itemKey(it)
      return !seen.has(k) && !!seen.add(k)
    })
  }, [q.data])
  const entry = useCallback((it: LibraryItem) => libraryEntry(it, t, (sid) => navigate(`/series/${sid}`)), [t, navigate])
  const { hasNextPage, isFetchingNextPage, fetchNextPage } = q
  // Once everything is loaded the counts must match what the server last reported; if not (data moved while we
  // paged), reload all pages from the start once, which gives a consistent snapshot.
  const repairs = useRef({ id, n: 0 })
  useEffect(() => {
    if (repairs.current.id !== id) repairs.current = { id, n: 0 }
    if (!q.data || hasNextPage || q.isFetching || repairs.current.n >= 2) return
    const count = (type: LibraryItem['type']) => items.filter((it) => it.type === type).length
    const last = (phase: Param['phase']) => q.data.pages.findLast((p) => p.param.phase === phase)
    const bad = (phase: Param['phase'], type: LibraryItem['type']) => {
      const p = last(phase)
      return !!p && count(type) !== p.total
    }
    if (bad('series', 'series') || bad('books', 'book')) {
      repairs.current.n++
      void q.refetch()
    }
  }, [q, id, items, hasNextPage])
  const sentinel = useLoadMore(() => void fetchNextPage(), !!hasNextPage && !isFetchingNextPage && !search.q)

  if (libs.data && !lib) return <Navigate to="/library" replace />

  return (
    <div className="page-wide">
      <div className="page-head">
        <BackButton to="/library" label={t('library.title')} />
        <div className="page-head-text">
          <h1 className="page-title">{lib?.name}</h1>
          {lib && (
            <span className="page-meta">
              {t('library.series', { count: lib.series_count })} · {t('library.volumes', { count: lib.book_count })}
            </span>
          )}
        </div>
        <SearchField text={search.text} onChange={search.setText} onClear={search.clear} placeholder={lib ? t('search.placeholderIn', { name: lib.name }) : t('search.placeholder')} />
        {canRefresh && lib && (
          <div className="page-actions">
            <ReviewLink libraryId={lib.id} />
            <MetadataRefresh libraryId={lib.id} />
          </div>
        )}
      </div>
      {search.q ? (
        <Fade id="results">
          <SearchResults q={search.q} library={id} />
        </Fade>
      ) : (
        <Fade id="shelves">
          {q.isError && <p className="error">{t('errors.network')}</p>}
          {q.isSuccess && items.length === 0 && !hasNextPage && <p className="muted">{t('library.empty')}</p>}
          <Shelves items={items} size={itemSize} keyOf={itemKey} entry={entry} />
          <div ref={sentinel} className="sentinel" aria-hidden="true" />
          {isFetchingNextPage && <p className="muted" aria-busy>{t('library.loading')}</p>}
        </Fade>
      )}
    </div>
  )
}
