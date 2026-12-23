import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import type { User } from '../api/account'
import { DownloadsCard, WatchedCard } from '../components/requests/AsideCards'
import { Svg } from '../components/requests/icons'
import { PATH } from '../components/requests/paths'
import { RequestsList } from '../components/requests/RequestsList'
import { Results, type TypeChoice } from '../components/requests/SearchResults'
import { segStyle } from '../components/seg'

const TYPES: TypeChoice[] = ['all', 'book', 'manga', 'comic']

/** Requests page: search for a title, ask for it, follow the requests. */
export default function Requests({ user }: { user: User }) {
  const { t } = useTranslation()
  const staff = user.role !== 'reader'
  const admin = user.role === 'admin'
  const [query, setQuery] = useState('')
  const [type, setType] = useState<TypeChoice>('all')
  const [searched, setSearched] = useState<{ q: string; type: TypeChoice } | null>(null)

  const submit = (e: FormEvent) => {
    e.preventDefault()
    const q = query.trim()
    if (q) setSearched({ q, type })
  }

  return (
    <div className={`req-page${staff ? ' with-aside' : ''}`}>
      <main className="req-main">
        <div className="page-head">
          <div className="page-head-text">
            <h1 className="page-title">{t('req.title')}</h1>
            <span className="page-meta">{t('req.subtitle')}</span>
          </div>
          {admin && (
            <div className="page-actions req-phone-only">
              <Link to="/admin/downloads" className="btn icon" aria-label={t('req.downloads.manage')} title={t('req.downloads.manage')}>
                <Svg d={PATH.down} />
              </Link>
            </div>
          )}
        </div>

        <form className="req-search" role="search" onSubmit={submit}>
          <label className="req-field">
            <Svg d={PATH.search} size={18} />
            <input type="search" value={query} placeholder={t('req.search.placeholder')} aria-label={t('req.search.placeholder')} onChange={(e) => setQuery(e.target.value)} enterKeyHint="search" autoComplete="off" />
          </label>
          <div className="seg" style={segStyle(TYPES.length, TYPES.indexOf(type))} role="group" aria-label={t('req.search.type')}>
            {TYPES.map((k) => (
              <button key={k} type="button" aria-pressed={type === k} onClick={() => setType(k)}>
                {t(k === 'all' ? 'req.type.all' : `kinds.${k}`)}
              </button>
            ))}
          </div>
          <button type="submit" className="btn primary req-go" disabled={query.trim() === ''}>
            {t('req.search.go')}
          </button>
        </form>

        {searched ? <Results search={searched} onClose={() => setSearched(null)} /> : <RequestsList staff={staff} admin={admin} />}
      </main>
      {staff && (
        <aside className="req-aside">
          <DownloadsCard admin={admin} />
          <WatchedCard />
        </aside>
      )}
    </div>
  )
}
