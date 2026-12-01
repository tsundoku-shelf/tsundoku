import { useQuery } from '@tanstack/react-query'
import { motion } from 'motion/react'
import { useTranslation } from 'react-i18next'

type Health = { status: string }

export default function App() {
  const { t } = useTranslation()
  const health = useQuery({
    queryKey: ['health'],
    queryFn: async (): Promise<Health> => {
      const res = await fetch('/api/v1/health')
      if (!res.ok) throw new Error(`HTTP ${res.status}`)
      return res.json()
    },
  })

  return (
    <main className="shell">
      <motion.div
        className="stack"
        initial="hidden"
        animate="shown"
        variants={{ shown: { transition: { staggerChildren: 0.12 } } }}
      >
        {['#41b3a3', '#c38d9e', '#e8a87c'].map((color) => (
          <motion.span
            key={color}
            className="spine"
            style={{ background: color }}
            variants={{ hidden: { y: -40, opacity: 0 }, shown: { y: 0, opacity: 1 } }}
            transition={{ type: 'spring', stiffness: 260, damping: 20 }}
          />
        ))}
      </motion.div>
      <h1>Tsundoku</h1>
      <p className="tagline">{t('app.tagline')}</p>
      <p className="status">
        {t('app.serverStatus', {
          status: health.isPending ? '…' : health.isError ? t('app.serverUnreachable') : health.data.status,
        })}
      </p>
    </main>
  )
}
