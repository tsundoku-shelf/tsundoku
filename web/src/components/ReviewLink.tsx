import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { usePendingCount } from '../metadata'

/** Link to the review queue of a library with the number of matches waiting for a decision. */
export function ReviewLink({ libraryId, always = false }: { libraryId: number; always?: boolean }) {
  const { t } = useTranslation()
  const count = usePendingCount(libraryId, true).data ?? 0
  if (count === 0 && !always) return null
  return (
    <Link to={`/library/${libraryId}/review`} className="chip review-link" aria-label={t('metadata.review.link', { count })}>
      {t('metadata.review.short')}
      {count > 0 && <span className="count">{count}</span>}
    </Link>
  )
}
