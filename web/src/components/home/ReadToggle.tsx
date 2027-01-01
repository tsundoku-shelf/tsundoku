import { useTranslation } from 'react-i18next'
import type { Book } from '../../api/books'
import { toggleProps, useQuickRead } from '../quickRead'
import { ReadRing } from '../ReadRing'
import { stateOf } from '../shelf/state'

/** The one-tap read/unread ring of the home page. Beside the links of a book, never inside one. */
export function ReadToggle({ book, className = '' }: { book: Book; className?: string }) {
  const { t } = useTranslation()
  const toggle = useQuickRead({ hold: true })
  const read = stateOf(book.progress?.percent ?? 0) === 'read'
  const props = toggleProps(t, { kind: 'book', id: book.id, seriesId: book.series_id, title: book.title }, read, toggle)
  return (
    <button type="button" className={`read-toggle ${className}`.trim()} aria-pressed={read} aria-label={props.label} title={props.label} onClick={props.onToggle}>
      <ReadRing read={read} />
    </button>
  )
}
