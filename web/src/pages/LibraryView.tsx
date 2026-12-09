import { useQuery } from '@tanstack/react-query'
import { useCallback, useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { Navigate, useNavigate, useParams } from 'react-router'
import { useAuth, atLeast } from '../auth'
import { api, type Library } from '../api'
import { MetadataRefresh } from '../components/MetadataRefresh'
import { ReviewLink } from '../components/ReviewLink'
import { itemKey, itemSize, libraryEntry, type LibraryItem } from '../components/shelf/entries'
import { VirtualShelves, type ShelfSection } from '../components/shelf/VirtualShelves'
import { libraryItemsQuery } from '../components/useLibraryItems'
import { LibrarySort } from '../components/LibrarySort'
import { useLibrarySort } from '../components/useLibrarySort'
import { Fade, SearchField, SearchResults } from '../components/LibrarySearch'
import { useLibrarySearch } from '../components/useLibrarySearch'
import { BackButton } from './BackButton'

/** One library: all series bundles, then the standalone volumes, wrapped onto shelves. All of it is loaded at once and rendered virtually. */
export default function LibraryView() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const id = Number(useParams().id)
  const canRefresh = atLeast(useAuth().data?.user?.role, 'librarian')
  const libs = useQuery({ queryKey: ['libraries'], queryFn: () => api<Library[]>('GET', '/libraries') })
  const lib = libs.data?.find((l) => l.id === id)
  const search = useLibrarySearch()

  const sort = useLibrarySort(id)
  // Wait for the saved order, so the shelves are not loaded twice.
  const q = useQuery({ ...libraryItemsQuery(id, sort.sort, sort.order), enabled: sort.ready })
  const entry = useCallback((it: LibraryItem) => libraryEntry(it, t, (sid) => navigate(`/series/${sid}`)), [t, navigate])
  const sections = useMemo<ShelfSection<LibraryItem>[]>(
    () => [
      {
        key: id,
        items: q.data,
        note: q.isError && !q.data ? <p className="error">{t('errors.network')}</p> : q.data?.length === 0 ? <p className="muted">{t('library.empty')}</p> : undefined,
      },
    ],
    [id, q.data, q.isError, t],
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
        {!search.q && <LibrarySort sort={sort.sort} order={sort.order} onChange={sort.set} />}
        {canRefresh && lib && (
          <div className="page-actions lib-head-actions">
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
          <VirtualShelves sections={sections} size={itemSize} keyOf={itemKey} entry={entry} restoreKey={`/library/${id}`} />
        </Fade>
      )}
    </div>
  )
}
