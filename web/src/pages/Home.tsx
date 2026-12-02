import { useQuery } from '@tanstack/react-query'
import { motion } from 'motion/react'
import { useState, type CSSProperties } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { api, type Book, type Library, type User } from '../api'
import { NewVolumes } from '../components/NewVolumes'
import { Spotlight } from '../components/Spotlight'
import { Cover } from '../components/shelf/Cover'
import { ShelfBoard } from '../components/shelf/ShelfBoard'

function greetingKey(hour: number) {
  return hour < 11 ? 'morning' : hour < 18 ? 'day' : 'evening'
}

export default function Home({ user }: { user: User }) {
  const { t, i18n } = useTranslation()
  const [hour] = useState(() => new Date().getHours())
  const name = user.display_name || user.username
  const libs = useQuery({ queryKey: ['libraries'], queryFn: () => api<Library[]>('GET', '/libraries') })
  const reading = useQuery({ queryKey: ['books', 'continue'], queryFn: () => api<Book[]>('GET', '/books/continue?limit=6') })
  const recent = useQuery({ queryKey: ['books', 'recent'], queryFn: () => api<Book[]>('GET', '/books/recent?limit=12') })
  const total = libs.data?.reduce((n, l) => n + l.book_count, 0) ?? 0
  const percent = new Intl.NumberFormat(i18n.language, { style: 'percent' })

  return (
    <div className="home">
      <div className="home-main">
        <motion.div initial={{ opacity: 0, y: 10 }} animate={{ opacity: 1, y: 0 }} transition={{ duration: 0.3 }}>
          <h1 className="greeting">{t(`home.greeting.${greetingKey(hour)}`, { name })}</h1>
          {libs.data && libs.data.length > 0 && (
            <p className="muted sub">{t('home.summary', { count: total, libraries: libs.data.length })}</p>
          )}
        </motion.div>

        {libs.data && libs.data.length === 0 && (
          <p className="muted">{user.role === 'admin' ? t('home.noLibrariesAdmin') : t('home.noLibraries')}</p>
        )}

        {reading.data && reading.data.length > 0 && (
          <section aria-labelledby="h-continue">
            <h2 id="h-continue" className="label">
              {t('home.continue')}
            </h2>
            <ul className="reading-list">
              {reading.data.map((b) => (
                <li key={b.id}>
                  <Link to={`/read/${b.id}`} className="reading-row">
                    <span className="thumb">
                      <Cover src={b.cover_url} title={b.title} />
                    </span>
                    <span className="reading-text">
                      <span className="reading-title">{b.title}</span>
                      <span className="muted small">{[b.authors.map((a) => a.name).join(', '), b.series_title].filter(Boolean).join(' · ')}</span>
                    </span>
                    <span className="reading-progress">
                      <span className="muted small">{percent.format(b.progress?.percent ?? 0)}</span>
                      <span className="bar" aria-hidden="true">
                        <span style={{ width: `${Math.round((b.progress?.percent ?? 0) * 100)}%` }} />
                      </span>
                    </span>
                  </Link>
                </li>
              ))}
            </ul>
          </section>
        )}

        {libs.data && libs.data.length > 0 && (
          <section aria-labelledby="h-new">
            <div className="section-head">
              <h2 id="h-new" className="label">
                {t('home.new')}
              </h2>
              <Link to="/library" className="more">
                {t('home.toLibrary')}
              </Link>
            </div>
            {recent.data && recent.data.length === 0 && <p className="muted">{t('home.nothingNew')}</p>}
            {recent.isError && <p className="error">{t('errors.network')}</p>}
            {recent.data && recent.data.length > 0 && (
              <div className="shelf" style={{ '--shelf-h': '112px' } as CSSProperties}>
                <div className="shelf-scroll" role="group" aria-label={t('home.new')} tabIndex={0}>
                  <div className="shelf-inner">
                    <motion.ul
                      className="new-row"
                      initial="hidden"
                      animate="shown"
                      variants={{ shown: { transition: { staggerChildren: 0.04 } } }}
                    >
                      {recent.data.map((b) => (
                        <motion.li key={b.id} variants={{ hidden: { opacity: 0, y: 12 }, shown: { opacity: 1, y: 0 } }}>
                          <Link to={`/read/${b.id}`} className="cover-link" aria-label={t('library.readVolume', { title: b.title })}>
                            <Cover src={b.cover_url} title={b.title} className="cover-lift" />
                          </Link>
                        </motion.li>
                      ))}
                    </motion.ul>
                    <ShelfBoard />
                  </div>
                </div>
              </div>
            )}
          </section>
        )}
      </div>

      <aside className="home-aside">
        <Spotlight />
        <NewVolumes />
      </aside>
    </div>
  )
}
