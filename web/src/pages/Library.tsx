import { useQueries, useQuery } from '@tanstack/react-query'
import { useCallback, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate } from 'react-router'
import { useAuth } from '../auth'
import { api, type Library as Lib } from '../api'
import { fitItem, itemKey, itemSize, libraryEntry, type LibraryItem } from '../components/shelf/entries'
import { VirtualShelves, type ShelfSection } from '../components/shelf/VirtualShelves'
import { libraryItemsQuery } from '../components/useLibraryItems'
import { segStyle } from '../components/seg'
import { LibrarySort } from '../components/LibrarySort'
import { useLibrarySort } from '../components/useLibrarySort'
import { Fade, SearchField, SearchResults } from '../components/LibrarySearch'
import { useLibrarySearch } from '../components/useLibrarySearch'
import { LoadError } from '../components/LoadError'

const KINDS: Lib['kind'][] = ['book', 'manga', 'comic']

// Kept while a series page is open, so back returns to the same view.
let lastFilter: 'all' | Lib['kind'] = 'all'

/** The whole library as shelves: one row per library, filtered by kind. */
export default function Library() {
  const { t } = useTranslation()
  const admin = useAuth().data?.user?.role === 'admin'
  const libs = useQuery({ queryKey: ['libraries'], queryFn: () => api<Lib[]>('GET', '/libraries') })
  const [filter, setFilterState] = useState(lastFilter)
  const setFilter = (k: 'all' | Lib['kind']) => setFilterState((lastFilter = k))
  const kinds = KINDS.filter((k) => libs.data?.some((l) => l.kind === k))
  const search = useLibrarySearch()
  const shown = useMemo(() => libs.data?.filter((l) => filter === 'all' || l.kind === filter) ?? [], [libs.data, filter])
  const navigate = useNavigate()
  const entry = useCallback((it: LibraryItem) => libraryEntry(it, t, (id) => navigate(`/series/${id}`)), [t, navigate])
  // One request pair per library, all of it: the shelves are virtualised, so every entry is there at once.
  const sort = useLibrarySort('all')
  const lists = useQueries({
    queries: shown.map((l) => ({ ...libraryItemsQuery(l.id, sort.sort, sort.order), enabled: sort.ready })),
    combine: (rs) => rs.map((r) => ({ items: r.data, error: r.isError, retry: () => void r.refetch() })),
  })
  const sections = useMemo<ShelfSection<LibraryItem>[]>(
    () =>
      shown.map((l, i) => {
        const { items, error, retry } = lists[i] ?? {}
        return {
          key: l.id,
          label: l.name,
          items,
          head: (
            <div className="section-head">
              <h2 id={`lib-${l.id}`} className="label">
                {l.name}
              </h2>
              <Link to={`/library/${l.id}`} className="more">
                {t('library.series', { count: l.series_count })} · {t('library.volumes', { count: l.book_count })}
              </Link>
            </div>
          ),
          note: error && !items ? <LoadError onRetry={retry} /> : items?.length === 0 ? <p className="muted">{t('library.empty')}</p> : undefined,
        }
      }),
    [shown, lists, t],
  )

  return (
    <div className="page-wide">
      <div className="page-head">
        <div className="page-head-text">
          <h1 className="page-title">{t('library.title')}</h1>
        </div>
        <SearchField text={search.text} onChange={search.setText} onClear={search.clear} placeholder={t('search.placeholder')} />
        {!search.q && <LibrarySort sort={sort.sort} order={sort.order} onChange={sort.set} />}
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
      {libs.isError && <LoadError onRetry={() => void libs.refetch()} />}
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
          <VirtualShelves sections={sections} size={itemSize} fit={fitItem} keyOf={itemKey} entry={entry} restoreKey="/library" />
        </Fade>
      )}
    </div>
  )
}
