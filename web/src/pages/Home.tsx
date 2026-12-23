import { useQuery } from '@tanstack/react-query'
import { motion } from 'motion/react'
import { useRef, useState, type CSSProperties } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { api, type Book, type Library, type User } from '../api'
import { InstallHint } from '../pwa/InstallHint'
import { NewVolumes } from '../components/NewVolumes'
import { Spotlight } from '../components/Spotlight'
import { Cover } from '../components/shelf/Cover'
import { useWidth } from '../components/shelf/rows'
import { ShelfBoard } from '../components/shelf/ShelfBoard'
import { COMPACT_QUERY, useMedia } from '../components/shelf/spines'
import { LoadError } from '../components/LoadError'
import { bookDetailPath } from '../components/bookMeta'
import { InfoIcon } from '../components/icons'

function greetingKey(hour: number) {
  return hour < 11 ? 'morning' : hour < 18 ? 'day' : 'evening'
}

/** Width, height (both in units of the hero scale) and palette slot of the decorative spines. */
const HERO = [
  [26, 150, 1],
  [22, 132, 2],
  [30, 158, 3],
  [24, 140, 4],
  [28, 152, 5],
  [32, 160, 7],
  [22, 128, 8],
]

export default function Home({ user }: { user: User }) {
  const { t, i18n } = useTranslation()
  const [hour] = useState(() => new Date().getHours())
  const name = user.display_name || user.username
  const libs = useQuery({ queryKey: ['libraries'], queryFn: () => api<Library[]>('GET', '/libraries') })
  const reading = useQuery({ queryKey: ['books', 'continue'], queryFn: () => api<Book[]>('GET', '/books/continue?limit=6') })
  const recent = useQuery({ queryKey: ['books', 'recent'], queryFn: () => api<Book[]>('GET', '/books/recent?limit=40') })
  const total = libs.data?.reduce((n, l) => n + l.book_count, 0) ?? 0
  const percent = new Intl.NumberFormat(i18n.language, { style: 'percent' })

  // Only as many new books as fit the column, so the row never runs under the aside.
  const main = useRef<HTMLDivElement>(null)
  const width = useWidth(main)
  const compact = useMedia(COMPACT_QUERY)
  const cover = compact ? 61 : 91
  const gap = compact ? 10 : 14
  const fit = Math.max(1, Math.floor((width - 24 + gap) / (cover + gap)))
  const fresh = recent.data?.slice(0, fit)

  return (
    <div className="home">
      <section className="hero">
        <motion.div className="hero-text" initial={{ opacity: 0, y: 10 }} animate={{ opacity: 1, y: 0 }} transition={{ duration: 0.3 }}>
          <h1 className="greeting">{t(`home.greeting.${greetingKey(hour)}`, { name })}</h1>
          {libs.data && libs.data.length > 0 && (
            <p className="muted sub">{t('home.summary', { count: total, libraries: libs.data.length })}</p>
          )}
        </motion.div>
        <div className="hero-shelf" aria-hidden="true">
          <div className="au-row">
            {HERO.map(([w, h, c], i) => (
              <span key={i} className="au-in" style={{ animationDelay: `${200 + i * 110}ms` }}>
                <span className="au-hopper">
                  <span
                    className="au-sp"
                    style={{ width: `calc(${w}px * var(--hk))`, height: `calc(${h}px * var(--hk))`, background: `var(--spine-${c}-bg)`, color: `var(--spine-${c}-fg)` } as CSSProperties}
                  />
                </span>
              </span>
            ))}
          </div>
          <ShelfBoard />
        </div>
      </section>

      <InstallHint />

      <div className="home-grid">
        <div ref={main} className="home-main">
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
                  <li key={b.id} className="reading-item">
                    <Link to={`/read/${b.id}`} className="reading-row">
                      <span className="thumb">
                        <Cover src={b.cover_url} title={b.title} />
                      </span>
                      <span className="reading-text">
                        <span className="reading-title">{b.title}</span>
                        <span className="muted small">{[b.authors.map((a) => a.display_name || a.name).join(', '), b.series_title].filter(Boolean).join(' · ')}</span>
                        <span className="reading-progress">
                          <span className="bar" aria-hidden="true">
                            <span style={{ width: `${Math.round((b.progress?.percent ?? 0) * 100)}%` }} />
                          </span>
                          <span className="muted small">{percent.format(b.progress?.percent ?? 0)}</span>
                        </span>
                      </span>
                    </Link>
                    <Link to={bookDetailPath(b)} className="reading-details" aria-label={t('library.openVolume', { title: b.title })} title={t('home.details')}>
                      <InfoIcon size={20} />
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
              {recent.isError && <LoadError onRetry={() => void recent.refetch()} />}
              {fresh && fresh.length > 0 && (
                <div className="shelf new-shelf">
                  <div className="shelf-scroll" role="group" aria-label={t('home.new')}>
                    <div className="shelf-inner">
                      <motion.ul
                        className="new-row"
                        initial="hidden"
                        animate="shown"
                        variants={{ shown: { transition: { staggerChildren: 0.04 } } }}
                      >
                        {fresh.map((b) => (
                          <motion.li key={b.id} variants={{ hidden: { opacity: 0, y: 12 }, shown: { opacity: 1, y: 0 } }}>
                            <Link to={bookDetailPath(b)} className="cover-link" aria-label={t('library.openVolume', { title: b.title })}>
                              <Cover src={b.cover_url} title={b.title} />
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
    </div>
  )
}
