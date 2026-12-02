import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { motion } from 'motion/react'
import { useMemo, useRef } from 'react'
import { useTranslation } from 'react-i18next'
import { Navigate, useNavigate, useParams } from 'react-router'
import { useAuth, atLeast } from '../auth'
import { api, type Book, type Library, type Paged, type Series } from '../api'
import { MetadataRefresh } from '../components/MetadataRefresh'
import { ReviewLink } from '../components/ReviewLink'
import { itemKey, itemSize, libraryEntry, type LibraryItem } from '../components/shelf/entries'
import { Shelf } from '../components/shelf/Shelf'
import { splitRows, useWidth } from '../components/shelf/rows'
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

  const items = useMemo(() => q.data?.pages.flatMap((p) => p.items) ?? [], [q.data])
  const box = useRef<HTMLDivElement>(null)
  const width = useWidth(box)
  const rows = useMemo(() => splitRows(items, width, itemSize), [items, width])
  const { hasNextPage, isFetchingNextPage, fetchNextPage } = q
  const sentinel = useLoadMore(() => void fetchNextPage(), !!hasNextPage && !isFetchingNextPage)

  if (libs.data && !lib) return <Navigate to="/library" replace />

  return (
    <div className="page-wide">
      <div className="page-head">
        <BackButton to="/library" label={t('library.title')} />
        <div className="head-text">
          <h1>{lib?.name}</h1>
          {lib && (
            <span className="meta">
              {t('library.series', { count: lib.series_count })} · {t('library.volumes', { count: lib.book_count })}
            </span>
          )}
        </div>
        {canRefresh && lib && <ReviewLink libraryId={lib.id} />}
        {canRefresh && lib && <MetadataRefresh libraryId={lib.id} />}
      </div>
      {q.isError && <p className="error">{t('errors.network')}</p>}
      {q.isSuccess && items.length === 0 && !hasNextPage && <p className="muted">{t('library.empty')}</p>}
      <div ref={box} className="shelves">
        {rows.map((row, i) => (
          <motion.div
            key={itemKey(row[0])}
            className="shelf-row"
            initial={{ opacity: 0, y: 14 }}
            animate={{ opacity: 1, y: 0 }}
            transition={{ duration: 0.3, delay: Math.min(i, 5) * 0.06 }}
          >
            <Shelf entries={row.map((it) => libraryEntry(it, t, (sid) => navigate(`/series/${sid}`)))} />
          </motion.div>
        ))}
        <div ref={sentinel} className="sentinel" aria-hidden="true" />
      </div>
      {isFetchingNextPage && <p className="muted" aria-busy>{t('library.loading')}</p>}
    </div>
  )
}
