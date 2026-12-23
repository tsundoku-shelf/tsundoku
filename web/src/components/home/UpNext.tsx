import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api } from '../../api/client'
import type { Book } from '../../api/books'
import { BookCard } from './BookCard'

/** The next unread volume of series whose last volume is finished. */
export function UpNext() {
  const { t, i18n } = useTranslation()
  const q = useQuery({ queryKey: ['books', 'next'], queryFn: () => api<Book[]>('GET', '/books/next?limit=6') })
  if (!q.data || q.data.length === 0) return null
  const num = new Intl.NumberFormat(i18n.language)
  return (
    <section aria-labelledby="h-next">
      <h2 id="h-next" className="label">
        {t('home.next.title')}
      </h2>
      <ul className="reading-list">
        {q.data.map((b) => (
          <BookCard key={b.id} book={b}>
            {b.number != null && <span className="small next-volume">{t('home.next.volume', { number: num.format(b.number) })}</span>}
          </BookCard>
        ))}
      </ul>
    </section>
  )
}
