import { useQuery } from '@tanstack/react-query'
import { motion } from 'motion/react'
import { useState, type CSSProperties } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '../api/client'
import type { User } from '../api/account'
import type { Library } from '../api/libraries'
import { atLeast, useSetHomeHidden } from '../auth'
import { InstallHint } from '../pwa/InstallHint'
import { NewVolumes } from '../components/NewVolumes'
import { Spotlight } from '../components/Spotlight'
import { AlmostComplete } from '../components/home/AlmostComplete'
import { ByAuthor } from '../components/home/ByAuthor'
import { ComingSoon } from '../components/home/ComingSoon'
import { ContinueReading } from '../components/home/ContinueReading'
import { CustomiseSheet } from '../components/home/CustomiseSheet'
import { HOME_SECTIONS, withSection, type HomeSection } from '../components/home/logic'
import { NewOnShelf } from '../components/home/NewOnShelf'
import { OnTheWay } from '../components/home/OnTheWay'
import { ReadingYear } from '../components/home/ReadingYear'
import { UpNext } from '../components/home/UpNext'
import { ShelfBoard } from '../components/shelf/ShelfBoard'
import { SlidersIcon } from '../components/icons'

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
  const { t } = useTranslation()
  const [hour] = useState(() => new Date().getHours())
  const name = user.display_name || user.username
  const libs = useQuery({ queryKey: ['libraries'], queryFn: () => api<Library[]>('GET', '/libraries') })
  const total = libs.data?.reduce((n, l) => n + l.book_count, 0) ?? 0
  const hidden = user.home_hidden ?? []
  // Missing volumes are a matter for the staff: readers get neither the section nor its switch.
  const sections = HOME_SECTIONS.filter((id) => id !== 'almost' || atLeast(user.role, 'librarian'))
  const shown = (id: HomeSection) => sections.includes(id) && !hidden.includes(id)
  const save = useSetHomeHidden()
  const [customising, setCustomising] = useState(false)

  return (
    <div className="home">
      <section className="hero">
        <motion.div className="hero-text" initial={{ opacity: 0, y: 10 }} animate={{ opacity: 1, y: 0 }} transition={{ duration: 0.3 }}>
          <h1 className="greeting">{t(`home.greeting.${greetingKey(hour)}`, { name })}</h1>
          {libs.data && libs.data.length > 0 && (
            <p className="muted sub">{t('home.summary', { count: total, libraries: libs.data.length })}</p>
          )}
          <button type="button" className="home-customise" aria-haspopup="dialog" onClick={() => setCustomising(true)}>
            <SlidersIcon />
            {t('home.customise.button')}
          </button>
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
        <div className="home-main">
          {libs.data && libs.data.length === 0 && (
            <p className="muted">{user.role === 'admin' ? t('home.noLibrariesAdmin') : t('home.noLibraries')}</p>
          )}
          {!sections.some(shown) && <p className="muted">{t('home.customise.allHidden')}</p>}
          {shown('continue') && <ContinueReading />}
          {shown('next') && <UpNext />}
          {shown('new') && libs.data && libs.data.length > 0 && <NewOnShelf />}
          {shown('author') && <ByAuthor />}
          {shown('almost') && <AlmostComplete />}
        </div>

        {/* An aside without content is :empty and gives its column to the main one; a card still loading holds it (AsidePending). */}
        <aside className="home-aside">
          {shown('spotlight') && <Spotlight />}
          {shown('requests') && <OnTheWay />}
          {shown('upcoming') && <ComingSoon />}
          {shown('newvolumes') && <NewVolumes />}
          {shown('year') && <ReadingYear />}
        </aside>
      </div>

      <CustomiseSheet
        open={customising}
        sections={sections}
        hidden={hidden}
        failed={save.isError}
        onChange={(id, on) => save.mutate(withSection(hidden, id, on))}
        onClose={() => setCustomising(false)}
      />
    </div>
  )
}
