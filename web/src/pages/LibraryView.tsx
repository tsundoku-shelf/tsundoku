import { useQuery } from '@tanstack/react-query'
import { useCallback, useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { Navigate, useNavigate, useParams, useSearchParams } from 'react-router'
import { useAuth, atLeast } from '../auth'
import { api } from '../api/client'
import type { Library } from '../api/libraries'
import { AuthorsView } from '../components/authors/AuthorsView'
import { libraryAuthorsQuery } from '../components/authors/authors'
import { segStyle } from '../components/seg'
import { MetadataRefresh } from '../components/MetadataRefresh'
import { ReviewLink } from '../components/ReviewLink'
import { fitItem, itemKey, itemSize, libraryEntry, type LibraryItem } from '../components/shelf/entries'
import { useQuickRead } from '../components/quickRead'
import { AllRead, HideReadToggle } from '../components/HideRead'
import { filterRead } from '../components/shelf/hideRead'
import { VirtualShelves, type ShelfSection } from '../components/shelf/VirtualShelves'
import { MissingView } from '../components/missing/MissingView'
import { missingVolumesQuery } from '../components/missing/query'
import { libraryItemsQuery } from '../components/useLibraryItems'
import { LibrarySort } from '../components/LibrarySort'
import { useLibrarySort } from '../components/useLibrarySort'
import { Fade, SearchField, SearchResults } from '../components/LibrarySearch'
import { useLibrarySearch } from '../components/useLibrarySearch'
import { useStickyHead } from '../components/useStickyHead'
import { BackButton } from './BackButton'
import { LoadError } from '../components/LoadError'

/** One library: series bundles and standalone volumes mixed, wrapped onto shelves (or, with ?view=authors, its authors on shelves; with ?view=missing, its missing volumes). All of it is loaded at once and rendered virtually. */
export default function LibraryView() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const id = Number(useParams().id)
  // Librarians and admins: refresh the metadata, see the gaps.
  const canRefresh = atLeast(useAuth().data?.user?.role, 'librarian')
  const libs = useQuery({ queryKey: ['libraries'], queryFn: () => api<Library[]>('GET', '/libraries') })
  const lib = libs.data?.find((l) => l.id === id)
  const head = useStickyHead()
  const search = useLibrarySearch(head.toTop)
  // The view is in the address, so Back returns from the authors to the shelf.
  const [params, setParams] = useSearchParams()
  const views = (['shelf', 'authors', 'missing'] as const).filter((v) => v === 'shelf' || (v === 'authors' ? !!lib?.has_authors : canRefresh && (lib?.series_count ?? 0) > 0))
  const view = views.find((v) => v === params.get('view')) ?? 'shelf'
  const setView = (v: (typeof views)[number]) => {
    if (v !== view) head.toTop()
    setParams((p) => {
      if (v === 'shelf') p.delete('view')
      else p.set('view', v)
      return p
    })
  }
  const authors = useQuery({ ...libraryAuthorsQuery(id), enabled: view === 'authors' })
  const missing = useQuery({ ...missingVolumesQuery({ library: id }), enabled: view === 'missing' })

  const sort = useLibrarySort(id)
  const setSort: typeof sort.set = (field, order) => {
    if (field !== sort.sort || order !== sort.order) head.toTop()
    sort.set(field, order)
  }
  const { hideRead, setHideRead } = sort
  const { toTop } = head
  const toggleHideRead = useCallback(
    (hide: boolean) => {
      toTop()
      setHideRead(hide)
    },
    [toTop, setHideRead],
  )
  // Wait for the saved order, so the shelves are not loaded twice.
  const q = useQuery({ ...libraryItemsQuery(id, sort.sort, sort.order), enabled: sort.ready })
  const toggleRead = useQuickRead()
  const entry = useCallback((it: LibraryItem) => libraryEntry(it, t, (sid) => navigate(`/series/${sid}`), true, toggleRead), [t, navigate, toggleRead])
  const retry = q.refetch
  const { shown, hidden } = useMemo(() => filterRead(q.data, hideRead), [q.data, hideRead])
  const sections = useMemo<ShelfSection<LibraryItem>[]>(
    () => [
      {
        key: id,
        items: shown,
        note:
          q.isError && !q.data ? (
            <LoadError onRetry={() => void retry()} />
          ) : q.data?.length === 0 ? (
            <p className="muted">{t('library.empty')}</p>
          ) : shown?.length === 0 ? (
            <AllRead onShow={() => toggleHideRead(false)} />
          ) : undefined,
      },
    ],
    [id, q.data, shown, q.isError, retry, t, toggleHideRead],
  )

  if (libs.data && !lib) return <Navigate to="/library" replace />

  return (
    <div className="page-wide">
      <div ref={head.ref} className="page-head lib-head">
        <BackButton to="/library" label={t('library.title')} />
        <div className="page-head-text">
          <h1 className="page-title">{lib?.name}</h1>
          {lib && (
            <span className="page-meta">
              {t('library.series', { count: lib.series_count })} · {t('library.volumes', { count: lib.book_count })}
              {/* The count belongs to the shelf view, not to search results, authors or gaps. */}
              {!search.q && view === 'shelf' && hidden > 0 && ` · ${t('library.hidden', { count: hidden })}`}
            </span>
          )}
        </div>
        <SearchField text={search.text} onChange={search.setText} onClear={search.clear} placeholder={lib ? t('search.placeholderIn', { name: lib.name }) : t('search.placeholder')} />
        {!search.q && view === 'shelf' && (
          <div className="lib-shelf-tools">
            <LibrarySort sort={sort.sort} order={sort.order} onChange={setSort} />
            <HideReadToggle on={hideRead} onChange={toggleHideRead} />
          </div>
        )}
        {lib && (views.length > 1 || canRefresh) && (
          <div className="page-actions lib-head-actions">
            {views.length > 1 && (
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
          <AuthorsView libraryId={id} authors={authors.data} failed={authors.isError} top={head.bottom} restoreKey={`/library/${id}?view=authors`} />
        </Fade>
      ) : view === 'missing' ? (
        <Fade id="missing">
          <MissingView scope={{ library: id }} data={missing.data} failed={missing.isError} onRetry={() => void missing.refetch()} restoreKey={`/library/${id}?view=missing`} />
        </Fade>
      ) : (
        <Fade id="shelves">
          <VirtualShelves sections={sections} size={itemSize} fit={fitItem} keyOf={itemKey} entry={entry} restoreKey={`/library/${id}`} />
        </Fade>
      )}
    </div>
  )
}
