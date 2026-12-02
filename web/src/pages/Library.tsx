import { useQuery } from '@tanstack/react-query'
import { motion } from 'motion/react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate } from 'react-router'
import { api, type Book, type Library as Lib, type Paged, type Series } from '../api'
import { libraryEntry, type LibraryItem } from '../components/shelf/entries'
import { Shelf } from '../components/shelf/Shelf'

const KINDS: Lib['kind'][] = ['book', 'manga', 'comic']
const PREVIEW = 24

/** The whole library as shelves: one row per library, filtered by kind. */
export default function Library() {
  const { t } = useTranslation()
  const libs = useQuery({ queryKey: ['libraries'], queryFn: () => api<Lib[]>('GET', '/libraries') })
  const [filter, setFilter] = useState<'all' | Lib['kind']>('all')
  const kinds = KINDS.filter((k) => libs.data?.some((l) => l.kind === k))
  const shown = libs.data?.filter((l) => filter === 'all' || l.kind === filter) ?? []

  return (
    <div className="page-wide">
      <div className="page-head">
        <h1>{t('library.title')}</h1>
        {kinds.length > 1 && (
          <div role="group" aria-label={t('library.filter')} className="chips">
            {(['all', ...kinds] as const).map((k) => (
              <button key={k} type="button" className="chip" aria-pressed={filter === k} onClick={() => setFilter(k)}>
                {k === 'all' ? t('library.all') : t(`kinds.${k}`)}
              </button>
            ))}
          </div>
        )}
      </div>
      {libs.isError && <p className="error">{t('errors.network')}</p>}
      {libs.data?.length === 0 && <p className="muted">{t('home.noLibraries')}</p>}
      <div className="shelves">
        {shown.map((l, i) => (
          <motion.section
            key={l.id}
            aria-labelledby={`lib-${l.id}`}
            initial={{ opacity: 0, y: 16 }}
            animate={{ opacity: 1, y: 0 }}
            transition={{ duration: 0.3, delay: Math.min(i, 6) * 0.07 }}
          >
            <LibraryShelf library={l} />
          </motion.section>
        ))}
      </div>
    </div>
  )
}

function LibraryShelf({ library: l }: { library: Lib }) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const items = useQuery({
    queryKey: ['library', l.id, 'preview'],
    queryFn: async (): Promise<LibraryItem[]> => {
      const [series, books] = await Promise.all([
        api<Paged<Series>>('GET', `/libraries/${l.id}/series?limit=${PREVIEW}&offset=0`),
        api<Paged<Book>>('GET', `/libraries/${l.id}/books?standalone=1&limit=${PREVIEW}&offset=0`),
      ])
      return [...series.items.map((series) => ({ type: 'series' as const, series })), ...books.items.map((book) => ({ type: 'book' as const, book }))]
    },
  })
  return (
    <>
      <div className="section-head">
        <h2 id={`lib-${l.id}`} className="label">
          {l.name}
        </h2>
        <Link to={`/library/${l.id}`} className="more">
          {t('library.series', { count: l.series_count })} · {t('library.volumes', { count: l.book_count })}
        </Link>
      </div>
      {items.isError && <p className="error">{t('errors.network')}</p>}
      {items.data && items.data.length === 0 && <p className="muted">{t('library.empty')}</p>}
      {items.isPending && <div className="shelf-skeleton" aria-busy />}
      {items.data && items.data.length > 0 && (
        <Shelf label={l.name} entries={items.data.map((it) => libraryEntry(it, t, (id) => navigate(`/series/${id}`)))} />
      )}
    </>
  )
}
