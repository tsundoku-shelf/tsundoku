import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api, type Paged } from '../../api/client'
import type { Book, Series } from '../../api/books'
import type { Library } from '../../api/libraries'
import { SearchIcon } from '../icons'
import type { LibraryOrder, LibrarySortField } from '../useLibrarySort'
import { isOneShot, refKey, refOf, volumeCaption, type BoardRef } from './logic'
import { boardError, boardItemsQuery, useSetMember, type Board } from './queries'

const LIMIT = 20

type Result = { item: BoardRef; title: string; sub: string; cover: string }

/** The search behind the plus of a board: series and books, each with a checkbox for "on this board". */
export function AddToBoard({ board, sort, order, libraries }: { board: Board; sort: LibrarySortField; order: LibraryOrder; libraries: Library[] }) {
  const { t } = useTranslation()
  const [text, setText] = useState('')
  const [q, setQ] = useState('')
  useEffect(() => {
    const timer = setTimeout(() => setQ(text.trim()), 200)
    return () => clearTimeout(timer)
  }, [text])
  const found = useQuery({
    queryKey: ['search', 'board-add', q],
    queryFn: () => api<{ series: Paged<Series>; books: Paged<Book> }>('GET', `/search?${new URLSearchParams({ q, limit: String(LIMIT), offset: '0' })}`),
    enabled: q !== '',
    placeholderData: keepPreviousData,
  })
  const items = useQuery(boardItemsQuery(board.id, sort, order))
  const member = useSetMember()
  // What was ticked here, until the list of the board has caught up.
  const [ticked, setTicked] = useState(new Map<string, boolean>())
  const onBoard = new Set(items.data?.map((it) => refKey(refOf(it))))
  const checked = (r: BoardRef) => ticked.get(refKey(r)) ?? onBoard.has(refKey(r))
  const toggle = (item: BoardRef, on: boolean) => {
    const key = refKey(item)
    setTicked((m) => new Map(m).set(key, on))
    member.mutateAsync({ boardId: board.id, item, on }).catch(() =>
      setTicked((m) => {
        const next = new Map(m)
        next.delete(key)
        return next
      }),
    )
  }

  const library = (id: number) => libraries.find((l) => l.id === id)?.name
  const join = (...parts: (string | null | undefined)[]) => parts.filter(Boolean).join(' · ')
  const authorOf = (b: Book) => b.authors?.[0]?.display_name || b.authors?.[0]?.name
  const results: Result[] = []
  if (q && found.data) {
    const books = found.data.books.items
    // A one-shot is one entry: the series.
    const oneShots = new Map<number, Book>()
    for (const s of found.data.series.items) {
      const volumes = books.filter((b) => b.series_id === s.id)
      if (s.book_count === 1 && isOneShot(s, volumes)) oneShots.set(s.id, volumes[0])
    }
    for (const s of found.data.series.items) {
      const one = oneShots.get(s.id)
      const sub = one ? join(authorOf(one) ?? s.author, library(s.library_id)) : join(t('boards.seriesResult', { count: s.book_count }), library(s.library_id))
      results.push({ item: { type: 'series', id: s.id }, title: s.title, sub, cover: s.cover_url })
    }
    for (const b of books) {
      const item: BoardRef = { type: 'book', id: b.id }
      if (b.series_id !== null && oneShots.has(b.series_id) && !checked(item)) continue
      results.push({ item, title: volumeCaption(b), sub: join(authorOf(b), library(b.library_id)), cover: b.cover_url })
    }
  }

  return (
    <>
      <label className="board-search">
        <SearchIcon />
        <input data-autofocus type="search" className="board-input" value={text} maxLength={200} autoComplete="off" spellCheck={false} aria-label={t('search.label')} placeholder={t('search.placeholder')} onChange={(e) => setText(e.target.value)} />
      </label>
      {member.isError && (
        <p className="error small" role="alert">
          {boardError(t, member.error, 'items')}
        </p>
      )}
      {(found.isError || items.isError) && (
        <p className="error small" role="alert">
          {t('errors.network')}
        </p>
      )}
      <div className="board-results" aria-busy={found.isFetching}>
        {results.map((r) => (
          <label key={refKey(r.item)} className="board-result">
            <span className="board-thumb" aria-hidden="true">
              {r.cover && <img src={r.cover} alt="" loading="lazy" decoding="async" />}
            </span>
            <span className="board-choice-text">
              <span className="board-choice-name">{r.title}</span>
              <span className="board-choice-sub">{r.sub}</span>
            </span>
            <input type="checkbox" className="chk" checked={checked(r.item)} disabled={!items.data} onChange={(e) => toggle(r.item, e.target.checked)} />
          </label>
        ))}
        {q && found.data && !found.isPlaceholderData && results.length === 0 && (
          <p className="board-pop-note muted" role="status">
            {t('search.none', { q })}
          </p>
        )}
      </div>
    </>
  )
}
