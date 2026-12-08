import { useQuery } from '@tanstack/react-query'
import { useCallback, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate } from 'react-router'
import { useAuth } from '../auth'
import { api, type Book, type Library as Lib, type Paged, type Series } from '../api'
import { itemKey, itemSize, libraryEntry, type LibraryItem } from '../components/shelf/entries'
import { Shelves } from '../components/shelf/Shelf'
import { segStyle } from '../components/seg'
import { Fade, SearchField, SearchResults } from '../components/LibrarySearch'
import { useLibrarySearch } from '../components/useLibrarySearch'

const KINDS: Lib['kind'][] = ['book', 'manga', 'comic']
const PREVIEW = 24

/** The whole library as shelves: one row per library, filtered by kind. */
export default function Library() {
  const { t } = useTranslation()
  const admin = useAuth().data?.user?.role === 'admin'
  const libs = useQuery({ queryKey: ['libraries'], queryFn: () => api<Lib[]>('GET', '/libraries') })
  const [filter, setFilter] = useState<'all' | Lib['kind']>('all')
  const kinds = KINDS.filter((k) => libs.data?.some((l) => l.kind === k))
  const search = useLibrarySearch()
  const shown = libs.data?.filter((l) => filter === 'all' || l.kind === filter) ?? []

  return (
    <div className="page-wide">
      <div className="page-head">
        <div className="page-head-text">
          <h1 className="page-title">{t('library.title')}</h1>
        </div>
        <SearchField text={search.text} onChange={search.setText} onClear={search.clear} placeholder={t('search.placeholder')} />
        {kinds.length > 1 && (
          <div className="page-actions">
            <div role="group" aria-label={t('library.filter')} className="seg" style={segStyle(kinds.length + 1, ['all', ...kinds].indexOf(filter))}>
              {(['all', ...kinds] as const).map((k) => (
                <button key={k} type="button" aria-pressed={filter === k} onClick={() => setFilter(k)}>
                  {k === 'all' ? t('library.all') : t(`kinds.${k}`)}
                </button>
              ))}
            </div>
          </div>
        )}
      </div>
      {libs.isError && <p className="error">{t('errors.network')}</p>}
      {libs.data?.length === 0 && (
        <p className="muted">
          {admin ? t('home.noLibrariesAdmin') : t('home.noLibraries')}
          {admin && (
            <>
              {' '}
              <Link to="/admin/libraries">{t('libraries.createLink')}</Link>
            </>
          )}
        </p>
      )}
      {search.q ? (
        <Fade id="results">
          <SearchResults q={search.q} kind={filter === 'all' ? undefined : filter} />
        </Fade>
      ) : (
        <Fade id="shelves">
          <div className="shelves">
            {shown.map((l) => (
              <section key={l.id} aria-labelledby={`lib-${l.id}`}>
                <LibraryShelf library={l} />
              </section>
            ))}
          </div>
        </Fade>
      )}
    </div>
  )
}

function LibraryShelf({ library: l }: { library: Lib }) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const entry = useCallback((it: LibraryItem) => libraryEntry(it, t, (id) => navigate(`/series/${id}`)), [t, navigate])
  const items = useQuery({
    queryKey: ['library', l.id, 'preview'],
    queryFn: async () => {
      const [series, books] = await Promise.all([
        api<Paged<Series>>('GET', `/libraries/${l.id}/series?limit=${PREVIEW}&offset=0`),
        api<Paged<Book>>('GET', `/libraries/${l.id}/books?standalone=1&limit=${PREVIEW}&offset=0`),
      ])
      const items: LibraryItem[] = [...series.items.map((series) => ({ type: 'series' as const, series })), ...books.items.map((book) => ({ type: 'book' as const, book }))]
      // The preview cuts both kinds at PREVIEW; `rest` is what only the library page shows.
      return { items, rest: series.total + books.total - items.length }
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
      {items.data && items.data.items.length === 0 && <p className="muted">{t('library.empty')}</p>}
      {items.isPending && <div className="shelf-skeleton" aria-busy />}
      {items.data && items.data.items.length > 0 && (
        <Shelves label={l.name} items={items.data.items} size={itemSize} keyOf={itemKey} entry={entry} />
      )}
      {items.data && items.data.rest > 0 && (
        <Link to={`/library/${l.id}`} className="btn shelf-more">
          {t('library.showAll', { count: items.data.items.length + items.data.rest })}
        </Link>
      )}
    </>
  )
}
