import { useQuery } from '@tanstack/react-query'
import { useCallback, useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { Navigate, useNavigate, useParams, useSearchParams } from 'react-router'
import { useAuth, atLeast } from '../auth'
import { api, type Library } from '../api'
import { AuthorsView } from '../components/authors/AuthorsView'
import { libraryAuthorsQuery } from '../components/authors/authors'
import { segStyle } from '../components/seg'
import { MetadataRefresh } from '../components/MetadataRefresh'
import { ReviewLink } from '../components/ReviewLink'
import { fitItem, itemKey, itemSize, libraryEntry, type LibraryItem } from '../components/shelf/entries'
import { useQuickRead } from '../components/quickRead'
import { VirtualShelves, type ShelfSection } from '../components/shelf/VirtualShelves'
import { libraryItemsQuery } from '../components/useLibraryItems'
import { LibrarySort } from '../components/LibrarySort'
import { useLibrarySort } from '../components/useLibrarySort'
import { Fade, SearchField, SearchResults } from '../components/LibrarySearch'
import { useLibrarySearch } from '../components/useLibrarySearch'
import { BackButton } from './BackButton'
import { LoadError } from '../components/LoadError'

/** One library: series bundles and standalone volumes mixed, wrapped onto shelves (or, with ?view=authors, its authors on shelves). All of it is loaded at once and rendered virtually. */
export default function LibraryView() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const id = Number(useParams().id)
  const canRefresh = atLeast(useAuth().data?.user?.role, 'librarian')
  const libs = useQuery({ queryKey: ['libraries'], queryFn: () => api<Library[]>('GET', '/libraries') })
  const lib = libs.data?.find((l) => l.id === id)
  const search = useLibrarySearch()
  // The view is in the address, so Back returns from the authors to the shelf.
  const [params, setParams] = useSearchParams()
  const view = params.get('view') === 'authors' && lib?.has_authors ? 'authors' : 'shelf'
  const views = ['shelf', 'authors'] as const
  const setView = (v: (typeof views)[number]) =>
    setParams((p) => {
      if (v === 'authors') p.set('view', 'authors')
      else p.delete('view')
      return p
    })
  const authors = useQuery({ ...libraryAuthorsQuery(id), enabled: view === 'authors' })

  const sort = useLibrarySort(id)
  // Wait for the saved order, so the shelves are not loaded twice.
  const q = useQuery({ ...libraryItemsQuery(id, sort.sort, sort.order), enabled: sort.ready })
  const toggleRead = useQuickRead()
  const entry = useCallback((it: LibraryItem) => libraryEntry(it, t, (sid) => navigate(`/series/${sid}`), true, toggleRead), [t, navigate, toggleRead])
  const retry = q.refetch
  const sections = useMemo<ShelfSection<LibraryItem>[]>(
    () => [
      {
        key: id,
        items: q.data,
        note: q.isError && !q.data ? <LoadError onRetry={() => void retry()} /> : q.data?.length === 0 ? <p className="muted">{t('library.empty')}</p> : undefined,
      },
    ],
    [id, q.data, q.isError, retry, t],
  )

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
        {!search.q && view === 'shelf' && <LibrarySort sort={sort.sort} order={sort.order} onChange={sort.set} />}
        {lib && (lib.has_authors || canRefresh) && (
          <div className="page-actions lib-head-actions">
            {lib.has_authors && (
              <div className="seg" style={segStyle(views.length, views.indexOf(view))} role="group" aria-label={t('library.view.label')}>
                {views.map((v) => (
                  <button key={v} type="button" aria-pressed={view === v} onClick={() => setView(v)}>
                    {t(`library.view.${v}`)}
                  </button>
                ))}
              </div>
            )}
            {canRefresh && (
              <>
                <ReviewLink libraryId={lib.id} />
                <MetadataRefresh libraryId={lib.id} />
              </>
            )}
          </div>
        )}
      </div>
      {search.q ? (
        <Fade id="results">
          <SearchResults q={search.q} library={id} />
        </Fade>
      ) : view === 'authors' ? (
        <Fade id="authors">
          <AuthorsView libraryId={id} authors={authors.data} failed={authors.isError} restoreKey={`/library/${id}?view=authors`} />
        </Fade>
      ) : (
        <Fade id="shelves">
          <VirtualShelves sections={sections} size={itemSize} fit={fitItem} keyOf={itemKey} entry={entry} restoreKey={`/library/${id}`} />
        </Fade>
      )}
    </div>
  )
}
