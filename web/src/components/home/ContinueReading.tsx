import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api } from '../../api/client'
import type { Book } from '../../api/books'
import { BookCard } from './BookCard'

export function ContinueReading() {
  const { t, i18n } = useTranslation()
  const q = useQuery({ queryKey: ['books', 'continue'], queryFn: () => api<Book[]>('GET', '/books/continue?limit=6') })
  if (!q.data || q.data.length === 0) return null
  const percent = new Intl.NumberFormat(i18n.language, { style: 'percent' })
  return (
    <section aria-labelledby="h-continue">
      <h2 id="h-continue" className="label">
        {t('home.continue')}
      </h2>
      <ul className="reading-list">
        {q.data.map((b) => (
          <BookCard key={b.id} book={b}>
            <span className="reading-progress">
              <span className="bar" aria-hidden="true">
                <span style={{ width: `${Math.round((b.progress?.percent ?? 0) * 100)}%` }} />
              </span>
              <span className="muted small">{percent.format(b.progress?.percent ?? 0)}</span>
            </span>
          </BookCard>
        ))}
      </ul>
    </section>
  )
}
