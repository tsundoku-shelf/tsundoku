import { useTranslation } from 'react-i18next'
import type { Book } from '../../api/books'
import { toggleProps, useQuickRead } from '../quickRead'
import { ReadRing } from '../ReadRing'
import { stateOf } from '../shelf/state'

/** The one-tap read/unread label of the home page. Beside the links of a book, never inside one. */
export function ReadToggle({ book }: { book: Book }) {
  const { t } = useTranslation()
  const toggle = useQuickRead({ hold: true })
  const read = stateOf(book.progress?.percent ?? 0) === 'read'
  const props = toggleProps(t, { kind: 'book', id: book.id, seriesId: book.series_id, title: book.title }, read, toggle)
  // The invisible ghost holds both words, so the slot keeps its width while the label hugs its own.
  return (
    <span className="read-slot">
      <button type="button" className="read-toggle" aria-pressed={read} aria-label={props.label} title={props.label} onClick={props.onToggle}>
        <ReadRing read={read} />
        {t(read ? 'library.state.read' : 'library.state.unread')}
      </button>
      <span className="read-ghost" aria-hidden="true">
        <span>{t('library.state.read')}</span>
        <span>{t('library.state.unread')}</span>
      </span>
    </span>
  )
}
