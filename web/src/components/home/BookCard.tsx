import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import type { Book } from '../../api/books'
import { bookDetailPath } from '../bookMeta'
import { InfoIcon } from '../icons'
import { Cover } from '../shelf/Cover'
import { ReadToggle } from './ReadToggle'

/** A card that opens the reader, with buttons to mark it read and for the details. `children` is the line below the title. */
export function BookCard({ book, children }: { book: Book; children?: ReactNode }) {
  const { t } = useTranslation()
  return (
    <li className="reading-item">
      <Link to={`/read/${book.id}`} className="reading-row">
        <span className="thumb">
          <Cover src={book.cover_url} title={book.title} />
        </span>
        <span className="reading-text">
          <span className="reading-title">{book.title}</span>
          <span className="muted small">{[book.authors.map((a) => a.display_name || a.name).join(', '), book.series_title].filter(Boolean).join(' · ')}</span>
          {children}
        </span>
      </Link>
      <div className="reading-actions">
        <ReadToggle book={book} />
        <Link to={bookDetailPath(book)} className="reading-details" aria-label={t('library.openVolume', { title: book.title })} title={t('home.details')}>
          <InfoIcon size={20} />
        </Link>
      </div>
    </li>
  )
}
