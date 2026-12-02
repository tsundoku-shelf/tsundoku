import { motion } from 'motion/react'
import type { CSSProperties, ReactNode } from 'react'
import { Logo } from '../components/Logo'

const spines = [
  { n: 1, h: 46 },
  { n: 2, h: 38 },
  { n: 3, h: 50 },
  { n: 4, h: 42 },
]

/** Centered card with the wordmark and a few animated spines, used for login and setup. */
export function AuthCard({ title, subtitle, children }: { title: string; subtitle?: string; children: ReactNode }) {
  return (
    <main className="auth-page">
      <motion.section
        className="card auth-card"
        initial={{ opacity: 0, y: 24, scale: 0.98 }}
        animate={{ opacity: 1, y: 0, scale: 1 }}
        transition={{ type: 'spring', stiffness: 260, damping: 24 }}
      >
        <div className="auth-logo">
          <Logo />
        </div>
        <motion.div
          className="auth-spines"
          aria-hidden
          initial="hidden"
          animate="shown"
          variants={{ shown: { transition: { staggerChildren: 0.1, delayChildren: 0.1 } } }}
        >
          {spines.map((s) => (
            <motion.span
              key={s.n}
              className="auth-spine"
              style={{ '--h': `${s.h}px`, background: `var(--spine-${s.n}-bg)` } as CSSProperties}
              variants={{ hidden: { y: -30, opacity: 0 }, shown: { y: 0, opacity: 1 } }}
              transition={{ type: 'spring', stiffness: 260, damping: 20 }}
            />
          ))}
        </motion.div>
        <div className="auth-board" aria-hidden="true" />
        <h1>{title}</h1>
        {subtitle && <p className="muted">{subtitle}</p>}
        {children}
      </motion.section>
    </main>
  )
}
