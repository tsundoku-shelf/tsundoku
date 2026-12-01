import { motion } from 'motion/react'
import type { ReactNode } from 'react'

const spines = ['#41b3a3', '#c38d9e', '#e8a87c']

/** Centered card with the animated book-stack logo, used for login and setup. */
export function AuthCard({ title, subtitle, children }: { title: string; subtitle?: string; children: ReactNode }) {
  return (
    <main className="auth-page">
      <motion.section
        className="card auth-card"
        initial={{ opacity: 0, y: 24, scale: 0.98 }}
        animate={{ opacity: 1, y: 0, scale: 1 }}
        transition={{ type: 'spring', stiffness: 260, damping: 24 }}
      >
        <motion.div
          className="stack"
          aria-hidden
          initial="hidden"
          animate="shown"
          variants={{ shown: { transition: { staggerChildren: 0.1, delayChildren: 0.1 } } }}
        >
          {spines.map((color) => (
            <motion.span
              key={color}
              className="spine"
              style={{ background: color }}
              variants={{ hidden: { y: -30, opacity: 0 }, shown: { y: 0, opacity: 1 } }}
              transition={{ type: 'spring', stiffness: 260, damping: 20 }}
            />
          ))}
        </motion.div>
        <h1>{title}</h1>
        {subtitle && <p className="muted">{subtitle}</p>}
        {children}
      </motion.section>
    </main>
  )
}
