import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useParams } from 'react-router'
import { api, ApiError } from '../api/client'
import type { Book, Series } from '../api/books'
import { atLeast, useAuth } from '../auth'
import { OnBoardButton } from '../components/boards/OnBoardButton'
import { isOneShot, volumeCaption } from '../components/boards/logic'
import { EditSheet } from '../components/metadata/EditSheet'
import { PencilIcon } from '../components/icons'
import { BookDetail, ReadButton, ReadToggle } from '../components/BookDetail'
import { OfflineButton } from '../components/OfflineButton'
import { NarrationButton } from '../components/NarrationButton'
import { bookMeta } from '../components/bookMeta'
import { BackButton } from './BackButton'
import { LoadError } from '../components/LoadError'

/** Detail page of one volume or book: summary, metadata and reading progress. Reading starts from here. */
export default function BookPage() {
  const { t } = useTranslation()
  const id = Number(useParams().id)
  const canEdit = atLeast(useAuth().data?.user?.role, 'librarian')
  const [editing, setEditing] = useState(false)
  const q = useQuery({ queryKey: ['book', id], queryFn: () => api<Book>('GET', `/books/${id}`) })
  const book = q.data
  const seriesId = book?.series_id ?? null
  // Same key as SeriesPage, so the series is shared and cached between the two pages.
  const sq = useQuery({
    queryKey: ['series', seriesId],
    queryFn: () => api<{ series: Series; books: Book[] }>('GET', `/series/${seriesId}`),
    enabled: seriesId !== null,
  })
  const backTo = book ? (book.series_id !== null ? `/series/${book.series_id}` : `/library/${book.library_id}`) : '/library'
  const metaLine = book ? bookMeta(book, t) : ''
  // A one-shot goes on a board as its series (known once the series has loaded).
  const oneShot = sq.data && isOneShot(sq.data.series, sq.data.books) ? sq.data.series : null

  return (
    <div className="page-wide book-page">
      <div className="page-head">
        <BackButton to={backTo} label={book?.series_title ?? t('library.title')} />
        <div className="page-head-text">
          <h1 className="page-title">{book?.title}</h1>
          {book && <span className="page-meta">{metaLine}</span>}
        </div>
        {book && (
          <div className="page-actions pair">
            {canEdit && (
              <button type="button" className="btn" aria-label={t('book.edit')} onClick={() => setEditing(true)}>
                <PencilIcon />
                <span className="lbl-long">{t('book.edit')}</span>
                <span className="lbl-short">{t('actions.edit')}</span>
              </button>
            )}
            <ReadToggle book={book} />
            <NarrationButton key={`n${book.id}`} book={book} />
            <OfflineButton key={`o${book.id}`} book={book} />
            {(seriesId === null || !sq.isPending) && (
              <OnBoardButton key={`s${book.id}`} item={oneShot ? { type: 'series', id: oneShot.id } : { type: 'book', id: book.id }} title={oneShot ? oneShot.title : volumeCaption(book)} />
            )}
            <ReadButton book={book} />
          </div>
        )}
      </div>
      {q.isError &&
        (q.error instanceof ApiError && q.error.status === 404 ? <LoadError kind="notFound" message={t('book.notFound')} /> : <LoadError onRetry={() => void q.refetch()} />)}
      {book && (
        <BookDetail
          book={book}
          siblings={sq.data?.books ?? []}
          variant="page"
          manage={canEdit}
          volumeTo={(b) => `/book/${b.id}`}
        />
      )}
      {editing && book && <EditSheet type="book" id={book.id} title={book.title} onClose={() => setEditing(false)} />}
    </div>
  )
}
