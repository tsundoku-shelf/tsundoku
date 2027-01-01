import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { api } from '../../api/client'
import type { Book } from '../../api/books'
import { CoverShelf } from './CoverShelf'

type ByAuthorData = { author: { id: number; name: string }; items: Book[] }

export function ByAuthor() {
  const { t } = useTranslation()
  const q = useQuery({
    queryKey: ['books', 'by-author'],
    // 204 (nothing to show) comes back as undefined, which a query may not hold.
    queryFn: () => api<ByAuthorData | undefined>('GET', '/books/by-author?limit=12').then((d) => d ?? null),
  })
  if (!q.data || q.data.items.length === 0) return null
  const { author, items } = q.data
  const title = t('home.author.title', { name: author.name })
  return (
    <section aria-labelledby="h-author">
      <div className="section-head">
        <h2 id="h-author" className="label">
          {title}
        </h2>
        <Link to={`/author/${author.id}`} className="more">
          {t('home.author.link')}
        </Link>
      </div>
      <CoverShelf key={author.id} books={items} label={title} showFormat />
    </section>
  )
}
