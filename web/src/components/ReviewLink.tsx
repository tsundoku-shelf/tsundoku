import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { usePendingCount } from '../api/metadata'

/** Link to the review queue of a library with the number of matches waiting for a decision. */
export function ReviewLink({ libraryId, always = false }: { libraryId: number; always?: boolean }) {
  const { t } = useTranslation()
  const count = usePendingCount(libraryId, true).data ?? 0
  if (count === 0 && !always) return null
  return (
    <Link to={`/library/${libraryId}/review`} className="btn review-link" aria-label={t('metadata.review.link', { count })} title={t('metadata.review.link', { count })}>
      <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
        <path d="M5 12.5l4.5 4.5L19 7.5" />
      </svg>
      <span className="btn-label">{t('metadata.review.short')}</span>
      {count > 0 && <span className="count">{count}</span>}
    </Link>
  )
}
