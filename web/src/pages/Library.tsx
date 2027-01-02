import { useQueries, useQuery } from '@tanstack/react-query'
import { useCallback, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate, useSearchParams } from 'react-router'
import { atLeast, useAuth } from '../auth'
import { api } from '../api/client'
import type { Library as Lib } from '../api/libraries'
import { fitItem, itemKey, itemSize, libraryEntry, type LibraryItem } from '../components/shelf/entries'
import { useQuickRead } from '../components/quickRead'
import { AllRead, HideReadToggle } from '../components/HideRead'
import { filterRead } from '../components/shelf/hideRead'
import { VirtualShelves, type ShelfSection } from '../components/shelf/VirtualShelves'
import { BoardsView } from '../components/boards/BoardsView'
import { AuthorsView } from '../components/authors/AuthorsView'
import { allAuthorsQuery } from '../components/authors/authors'
import { MissingView } from '../components/missing/MissingView'
import { missingVolumesQuery } from '../components/missing/query'
import { libraryItemsQuery } from '../components/useLibraryItems'
import { segStyle } from '../components/seg'
import { LibrarySort } from '../components/LibrarySort'
import { BOARD_SORT_FIELDS, useLibrarySort } from '../components/useLibrarySort'
import { Fade, SearchField, SearchResults } from '../components/LibrarySearch'
import { useLibrarySearch } from '../components/useLibrarySearch'
import { useStickyHead } from '../components/useStickyHead'
import { LoadError } from '../components/LoadError'

const KINDS: Lib['kind'][] = ['book', 'manga', 'comic']

// Kept while a series page is open, so back returns to the same view.
let lastFilter: 'all' | Lib['kind'] = 'all'

/** The whole library as shelves: one row per library (or, with ?view=boards, per board of the user), filtered by kind. */
export default function Library() {
  const { t } = useTranslation()
  const role = useAuth().data?.user?.role
  const admin = role === 'admin'
  const libs = useQuery({ queryKey: ['libraries'], queryFn: () => api<Lib[]>('GET', '/libraries') })
  const [filter, setFilterState] = useState(lastFilter)
  const kinds = KINDS.filter((k) => libs.data?.some((l) => l.kind === k))
  const head = useStickyHead()
  const search = useLibrarySearch(head.toTop)
  const setFilter = (k: 'all' | Lib['kind']) => {
    if (k !== filter) head.toTop()
    setFilterState((lastFilter = k))
  }
  const shown = useMemo(() => libs.data?.filter((l) => filter === 'all' || l.kind === filter) ?? [], [libs.data, filter])
  // The view is in the address, so Back returns from the authors to the shelves.
  const [params, setParams] = useSearchParams()
  const hasAuthors = shown.some((l) => l.has_authors)
  // The gaps are for librarians and admins.
  const hasGaps = atLeast(role, 'librarian') && shown.some((l) => l.series_count > 0)
  const views = (['shelf', 'boards', 'authors', 'missing'] as const).filter((v) => v === 'shelf' || (v === 'boards' ? !!libs.data?.length : v === 'authors' ? hasAuthors : hasGaps))
  const view = views.find((v) => v === params.get('view')) ?? 'shelf'
  const setView = (v: (typeof views)[number]) => {
    if (v !== view) head.toTop()
    setParams((p) => {
      if (v === 'shelf') p.delete('view')
      else p.set('view', v)
      return p
    })
  }
  const authors = useQuery({ ...allAuthorsQuery(filter === 'all' ? undefined : filter), enabled: view === 'authors' })
  const missing = useQuery({ ...missingVolumesQuery({ kind: filter === 'all' ? undefined : filter }), enabled: view === 'missing' })
  const navigate = useNavigate()
  const toggleRead = useQuickRead()
  const entry = useCallback((it: LibraryItem) => libraryEntry(it, t, (id) => navigate(`/series/${id}`), true, toggleRead), [t, navigate, toggleRead])
  // One request pair per library, all of it: the shelves are virtualised, so every entry is there at once.
  // The boards keep their own sort and "hide read" switch.
  const shelfSort = useLibrarySort('all')
  const boardSort = useLibrarySort('boards')
  const sort = view === 'boards' ? boardSort : shelfSort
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
  const showRead = useCallback(() => toggleHideRead(false), [toggleHideRead])
  const lists = useQueries({
    queries: shown.map((l) => ({ ...libraryItemsQuery(l.id, sort.sort, sort.order), enabled: sort.ready && view === 'shelf' })),
    combine: (rs) => rs.map((r) => ({ items: r.data, error: r.isError, retry: () => void r.refetch() })),
  })
  const sections = useMemo<ShelfSection<LibraryItem>[]>(
    () =>
      shown.map((l, i) => {
        const { items, error, retry } = lists[i] ?? {}
        const { shown: onShelf, hidden } = filterRead(items, hideRead)
        return {
          key: l.id,
          label: l.name,
          items: onShelf,
          head: (
            <div className="section-head">
              <h2 id={`lib-${l.id}`} className="label">
                {l.name}
              </h2>
              <Link to={`/library/${l.id}`} className="more">
                {t('library.series', { count: l.series_count })} · {t('library.volumes', { count: l.book_count })}
                {hidden > 0 && ` · ${t('library.hidden', { count: hidden })}`}
              </Link>
            </div>
          ),
          note: error && !items ? <LoadError onRetry={retry} /> : items?.length === 0 ? (
            <p className="muted">{t('library.empty')}</p>
          ) : onShelf?.length === 0 ? (
            <AllRead onShow={() => toggleHideRead(false)} />
          ) : undefined,
        }
      }),
    [shown, lists, t, hideRead, toggleHideRead],
  )

  return (
    <div className="page-wide">
      <div ref={head.ref} className="page-head lib-head">
        <div className="page-head-text">
          <h1 className="page-title">{t('library.title')}</h1>
        </div>
        <SearchField text={search.text} onChange={search.setText} onClear={search.clear} placeholder={t('search.placeholder')} />
        {!search.q && (view === 'shelf' || view === 'boards') && (
          <div className="lib-shelf-tools">
            <LibrarySort sort={sort.sort} order={sort.order} onChange={setSort} fields={view === 'boards' ? BOARD_SORT_FIELDS : undefined} />
            <HideReadToggle on={hideRead} onChange={toggleHideRead} />
          </div>
        )}
        {(kinds.length > 1 || views.length > 1) && (
          <div className="page-actions">
            {views.length > 1 && (
              <div className="seg" style={segStyle(views.length, views.indexOf(view))} role="group" aria-label={t('library.view.label')}>
                {views.map((v) => (
                  <button key={v} type="button" aria-pressed={view === v} onClick={() => setView(v)}>
                    {t(`library.view.${v}`)}
                  </button>
                ))}
              </div>
            )}
            {kinds.length > 1 && (
              <div role="group" aria-label={t('library.filter')} className="seg" style={segStyle(kinds.length + 1, ['all', ...kinds].indexOf(filter))}>
                {(['all', ...kinds] as const).map((k) => (
                  <button key={k} type="button" aria-pressed={filter === k} onClick={() => setFilter(k)}>
                    {k === 'all' ? t('library.all') : t(`kinds.${k}`)}
                  </button>
                ))}
              </div>
            )}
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
      ) : view === 'boards' ? (
        <Fade id="boards">
          <BoardsView libraries={libs.data ?? []} filter={filter} sort={sort.sort} order={sort.order} ready={sort.ready} hideRead={hideRead} onShowRead={showRead} entry={entry} />
        </Fade>
      ) : view === 'authors' ? (
        <Fade id="authors">
          <AuthorsView authors={authors.data} failed={authors.isError} top={head.bottom} restoreKey={`/library?view=authors&kind=${filter}`} />
        </Fade>
      ) : view === 'missing' ? (
        <Fade id="missing">
          <MissingView scope={{ kind: filter === 'all' ? undefined : filter }} data={missing.data} failed={missing.isError} onRetry={() => void missing.refetch()} restoreKey={`/library?view=missing&kind=${filter}`} />
        </Fade>
      ) : (
        <Fade id="shelves">
          <VirtualShelves sections={sections} size={itemSize} fit={fitItem} keyOf={itemKey} entry={entry} restoreKey="/library" />
        </Fade>
      )}
    </div>
  )
}
