import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { api } from '../../api/client'
import type { Book } from '../../api/books'
import { LoadError } from '../LoadError'
import { CoverShelf } from './CoverShelf'

export function NewOnShelf() {
  const { t } = useTranslation()
  const q = useQuery({ queryKey: ['books', 'recent'], queryFn: () => api<Book[]>('GET', '/books/recent?limit=40') })
  return (
    <section aria-labelledby="h-new">
      <div className="section-head">
        <h2 id="h-new" className="label">
          {t('home.new')}
        </h2>
        <Link to="/library" className="more">
          {t('home.toLibrary')}
        </Link>
      </div>
      {q.data && q.data.length === 0 && <p className="muted">{t('home.nothingNew')}</p>}
      {q.isError && <LoadError onRetry={() => void q.refetch()} />}
      {q.data && q.data.length > 0 && <CoverShelf books={q.data} label={t('home.new')} />}
    </section>
  )
}
