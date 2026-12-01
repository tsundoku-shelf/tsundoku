import { useQuery } from '@tanstack/react-query'
import { motion } from 'motion/react'
import { useTranslation } from 'react-i18next'
import { api, type Library, type User } from '../api'

export default function Home({ user }: { user: User }) {
  const { t } = useTranslation()
  const libs = useQuery({ queryKey: ['libraries'], queryFn: () => api<Library[]>('GET', '/libraries') })

  return (
    <>
      <h1>{t('home.greeting', { name: user.display_name || user.username })}</h1>
      <p className="muted">{t('app.tagline')}</p>
      {libs.data && libs.data.length === 0 && (
        <p className="muted">{user.role === 'admin' ? t('home.noLibrariesAdmin') : t('home.noLibraries')}</p>
      )}
      <motion.ul
        className="grid"
        initial="hidden"
        animate="shown"
        variants={{ shown: { transition: { staggerChildren: 0.05 } } }}
      >
        {libs.data?.map((l) => (
          <motion.li key={l.id} className="card" variants={{ hidden: { opacity: 0, y: 12 }, shown: { opacity: 1, y: 0 } }}>
            <h2>{l.name}</h2>
            <p className="muted">
              {t(`kinds.${l.kind}`)} · {t('home.counts', { series: l.series_count, books: l.book_count })}
            </p>
          </motion.li>
        ))}
      </motion.ul>
    </>
  )
}
