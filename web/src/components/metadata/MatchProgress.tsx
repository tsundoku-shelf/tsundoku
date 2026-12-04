import { useQueryClient } from '@tanstack/react-query'
import { motion, useReducedMotion } from 'motion/react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api, ApiError } from '../../api'
import { base, entryChanges, entryKey, useTargetJob, type Candidate, type MetadataEntry, type TargetType } from '../../metadata'
import { CloseIcon } from '../icons'

/** What the edit sheet remembers about a chosen match. */
export type MatchRun = {
  candidate: Candidate
  providerName: string
  /** The entry as it was when the match was chosen; compared with the result. */
  snapshot: MetadataEntry
  /** Changes with every retry, so the job is followed from the start. */
  nonce: number
}

export type MatchResult = ReturnType<typeof entryChanges> & { entry: MetadataEntry }

const STEPS = ['requested', 'asking', 'applying', 'done'] as const
const SPRING = { type: 'spring', stiffness: 380, damping: 30, mass: 0.8 } as const

/**
 * Shows what happens after a candidate was chosen: the job of the entry is followed (queued,
 * running, gone), then the entry is read again and compared with the snapshot. The finished card
 * says what was filled; the sheet highlights the fields.
 */
export function MatchProgress({
  type,
  id,
  run,
  result,
  onResult,
  onRetry,
  onDismiss,
}: {
  type: TargetType
  id: number
  run: MatchRun
  result: MatchResult | null
  onResult: (r: MatchResult) => void
  onRetry: () => void
  onDismiss: () => void
}) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const reduce = useReducedMotion()
  const job = useTargetJob(type, id, run.nonce, !result)
  const [loadError, setLoadError] = useState<unknown>(null)
  const finishing = useRef(false)
  const latest = useRef(onResult)
  useEffect(() => {
    latest.current = onResult
  })

  const state = job.data?.state
  const failed = state === 'failed' || !!job.error || !!loadError

  // The job is gone: read the entry again after a short beat, so the "applying" step is seen.
  useEffect(() => {
    if (state !== 'none' || finishing.current) return
    finishing.current = true
    let alive = true
    const wait = new Promise((r) => setTimeout(r, reduce ? 0 : 650))
    Promise.all([api<MetadataEntry>('GET', `${base(type, id)}/metadata`), wait])
      .then(([entry]) => {
        if (!alive) return
        qc.setQueryData(entryKey(type, id), entry)
        latest.current({ ...entryChanges(run.snapshot, entry), entry })
      })
      .catch((e) => {
        finishing.current = false
        if (alive) setLoadError(e)
      })
    return () => {
      alive = false
      finishing.current = false
    }
  }, [state, type, id, qc, run.snapshot, reduce])

  const active = result ? 3 : state === 'none' ? 2 : state === 'running' || state === 'retrying' || state === 'queued' ? 1 : 0
  const progress = result ? 1 : failed ? 0.33 : (active + (active === 1 && state === 'running' ? 0.5 : 0.15)) / 3
  const total = result ? result.all.length : 0
  const tone = failed ? 'failed' : result ? 'done' : 'busy'

  const summary = () => {
    if (!result) return null
    if (total === 0 && !result.cover) return t('metadata.match.nothing')
    const parts = []
    if (total > 0) parts.push(t('metadata.match.fields', { count: total }))
    if (result.cover) parts.push(t('metadata.match.cover'))
    return parts.join(', ')
  }

  const errorText = job.data?.error || (loadError instanceof ApiError ? loadError.message : '')

  return (
    <motion.section
      className={`match-card match-${tone}`}
      aria-live="polite"
      aria-label={t('metadata.match.title')}
      initial={reduce ? false : { opacity: 0, y: -10, scale: 0.97 }}
      animate={{ opacity: 1, y: 0, scale: 1 }}
      transition={SPRING}
    >
      <div className="match-head">
        <motion.span
          className="match-cover"
          initial={reduce ? false : { rotate: -6, scale: 0.8 }}
          animate={{ rotate: 0, scale: 1 }}
          transition={{ ...SPRING, delay: 0.08 }}
        >
          {run.candidate.cover_proxy ? <img src={run.candidate.cover_proxy} alt="" onError={(e) => (e.currentTarget.style.visibility = 'hidden')} /> : null}
        </motion.span>
        <div className="match-text">
          <p className="match-title">{run.candidate.title}</p>
          <p className="muted small match-sub">
            {failed ? t('metadata.match.failed', { provider: run.providerName }) : result ? t('metadata.match.from', { provider: run.providerName }) : t('metadata.match.working', { provider: run.providerName })}
          </p>
        </div>
        {(result || failed) && (
          <button type="button" className="tool" onClick={onDismiss} aria-label={t('actions.close')}>
            <CloseIcon />
          </button>
        )}
      </div>

      <div className="match-track" aria-hidden="true">
        <motion.span className="match-fill" initial={false} animate={{ scaleX: progress }} transition={reduce ? { duration: 0 } : { type: 'spring', stiffness: 120, damping: 20 }} />
      </div>
      <ol className="match-steps">
        {STEPS.map((s, i) => {
          const status = failed && i === 1 ? 'failed' : failed ? (i < 1 ? 'done' : 'todo') : i < active || (result && i === 3) ? 'done' : i === active ? 'active' : 'todo'
          return (
            <li key={s} className={`match-step ${status}`} aria-current={status === 'active' ? 'step' : undefined}>
              <motion.span
                className="match-dot"
                animate={status === 'done' ? { scale: [1, 1.25, 1] } : { scale: 1 }}
                transition={reduce ? { duration: 0 } : { type: 'spring', stiffness: 500, damping: 14 }}
              >
                {status === 'done' ? '✓' : status === 'failed' ? '!' : i + 1}
              </motion.span>
              <span className="match-label">{t(`metadata.match.step.${s}`)}</span>
            </li>
          )
        })}
      </ol>

      {state === 'retrying' && !failed && (
        <p className="muted small" style={{ overflowWrap: 'anywhere' }}>
          {t('metadata.match.retrying', { count: job.data?.retry_in ?? 0 })}
          {job.data?.error ? ` (${job.data.error})` : ''}
        </p>
      )}
      {failed && (
        <div className="match-fail">
          <p className="error small" role="alert">
            {errorText || t('metadata.match.unknownError')}
          </p>
          <button
            type="button"
            className="btn small"
            onClick={() => {
              setLoadError(null)
              onRetry()
            }}
          >
            {t('metadata.match.retry')}
          </button>
        </div>
      )}
      {result && (
        <motion.p className="match-summary" initial={reduce ? false : { opacity: 0, y: 6 }} animate={{ opacity: 1, y: 0 }} transition={SPRING}>
          {summary()}
        </motion.p>
      )}
    </motion.section>
  )
}
