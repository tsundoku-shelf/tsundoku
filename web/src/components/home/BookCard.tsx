import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import type { Book } from '../../api/books'
import { bookDetailPath } from '../bookMeta'
import { InfoIcon } from '../icons'
import { Cover } from '../shelf/Cover'
import { ReadToggle } from './ReadToggle'

/** A card that opens the reader, with buttons to mark it read and for the details. `children` stands before the toggle in the bottom line. */
export function BookCard({ book, children }: { book: Book; children?: ReactNode }) {
  const { t } = useTranslation()
  return (
    <li className="reading-item">
      <span className="thumb" aria-hidden="true">
        <Cover src={book.cover_url} title={book.title} />
      </span>
      <div className="reading-text">
        {/* The link is stretched over the whole card; the buttons lie above it. */}
        <Link to={`/read/${book.id}`} className="reading-title reading-link">
          {book.title}
        </Link>
        <span className="muted small">{[book.authors.map((a) => a.display_name || a.name).join(', '), book.series_title].filter(Boolean).join(' · ')}</span>
        <div className="reading-foot">
          {children}
          <ReadToggle book={book} />
        </div>
      </div>
      <Link to={bookDetailPath(book)} className="reading-details" aria-label={t('library.openVolume', { title: book.title })} title={t('home.details')}>
        <InfoIcon size={20} />
      </Link>
    </li>
  )
}
