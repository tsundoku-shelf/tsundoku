import { useQueryClient } from '@tanstack/react-query'
import { AnimatePresence, motion, useReducedMotion } from 'motion/react'
import { useEffect, useRef, useState, type KeyboardEvent } from 'react'
import { createPortal } from 'react-dom'
import { useTranslation } from 'react-i18next'
import { api, ApiError } from '../../api'
import { base, entryChanges, entryKey, useTargetJob, type Candidate, type MetadataEntry, type TargetType } from '../../metadata'
import { useBackClose } from '../useBackClose'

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
const FOCUSABLE = 'a[href], button:not(:disabled), input:not(:disabled), select:not(:disabled), textarea:not(:disabled), [tabindex]:not([tabindex="-1"])'
const SPRING = { type: 'spring', stiffness: 380, damping: 30, mass: 0.8 } as const

/**
 * Follows what happens after a candidate was chosen: the job of the entry (queued, running, gone),
 * then the entry is read again and compared with the snapshot. A centred modal above the sheet shows
 * the progress and, when done, what was filled. It can be minimised to a chip in the sheet header
 * (`slot`); the sheet highlights the changed fields.
 */
export function MatchProgress({
  type,
  id,
  run,
  result,
  slot,
  onResult,
  onRetry,
}: {
  type: TargetType
  id: number
  run: MatchRun
  result: MatchResult | null
  /** Where the compact status chip goes (the sheet header). */
  slot: HTMLElement | null
  onResult: (r: MatchResult) => void
  onRetry: () => void
}) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const reduce = useReducedMotion()
  const job = useTargetJob(type, id, run.nonce, !result)
  const [loadError, setLoadError] = useState<unknown>(null)
  const [open, setOpen] = useState(true)
  const [acked, setAcked] = useState(false)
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
  const tone = failed ? 'failed' : result ? 'done' : 'busy'
  const errorText = job.data?.error || (loadError instanceof ApiError ? loadError.message : '')
  const close = () => {
    setOpen(false)
    if (result) setAcked(true)
  }
  const retry = () => {
    setLoadError(null)
    setAcked(false)
    setOpen(true)
    onRetry()
  }

  const chipText = failed ? t('metadata.match.chip.failed') : result ? t('metadata.match.chip.done') : t('metadata.match.chip.running')
  const chip =
    slot && !open && !(result && acked)
      ? createPortal(
          <motion.button
            type="button"
            className={`match-chip match-${tone}`}
            onClick={() => setOpen(true)}
            aria-label={`${chipText}: ${run.candidate.title}. ${t('metadata.match.chip.open')}`}
            initial={reduce ? false : { opacity: 0, scale: 0.85 }}
            animate={{ opacity: 1, scale: 1 }}
            transition={SPRING}
          >
            <span className="match-chip-dot" aria-hidden="true">{tone === 'done' ? '✓' : tone === 'failed' ? '!' : ''}</span>
            <span className="match-chip-text">{chipText}</span>
            {tone === 'busy' && <span className="match-chip-bar" aria-hidden="true"><motion.span animate={{ scaleX: progress }} transition={reduce ? { duration: 0 } : { type: 'spring', stiffness: 120, damping: 20 }} /></span>}
          </motion.button>,
          slot,
        )
      : null

  return (
    <>
      {chip}
      {createPortal(
        <AnimatePresence>
          {open && (
            <MatchModal key="modal" run={run} result={result} failed={failed} tone={tone} state={state} active={active} progress={progress} errorText={errorText} retryIn={job.data?.retry_in ?? 0} jobError={job.data?.error} onClose={close} onRetry={retry} />
          )}
        </AnimatePresence>,
        document.body,
      )}
    </>
  )
}

function MatchModal({
  run,
  result,
  failed,
  tone,
  state,
  active,
  progress,
  errorText,
  retryIn,
  jobError,
  onClose,
  onRetry,
}: {
  run: MatchRun
  result: MatchResult | null
  failed: boolean
  tone: string
  state: string | undefined
  active: number
  progress: number
  errorText: string
  retryIn: number
  jobError?: string
  onClose: () => void
  onRetry: () => void
}) {
  const { t } = useTranslation()
  const reduce = useReducedMotion()
  const root = useRef<HTMLDivElement>(null)
  useBackClose(true, onClose)
  const [coverOk, setCoverOk] = useState(true)
  const [showDetails, setShowDetails] = useState(false)
  // The technical text, for the "Details" disclosure.
  const detailText = failed ? errorText || t('metadata.match.unknownError') : state === 'retrying' ? (jobError ?? '') : ''

  useEffect(() => {
    const before = document.activeElement as HTMLElement | null
    root.current?.focus()
    return () => {
      if (before && document.contains(before)) before.focus?.()
    }
  }, [])

  // The sheet below listens for Escape too (events bubble through portals): handle it here only.
  const onKey = (e: KeyboardEvent) => {
    if (e.key === 'Escape') {
      e.stopPropagation()
      onClose()
      return
    }
    if (e.key !== 'Tab' || !root.current) return
    const items = [...root.current.querySelectorAll<HTMLElement>(FOCUSABLE)].filter((el) => el.offsetParent !== null)
    if (items.length === 0) {
      e.preventDefault()
      return
    }
    const first = items[0]
    const last = items[items.length - 1]
    if (e.shiftKey && (document.activeElement === first || document.activeElement === root.current)) {
      e.preventDefault()
      last.focus()
    } else if (!e.shiftKey && document.activeElement === last) {
      e.preventDefault()
      first.focus()
    }
  }

  const fields = result?.all ?? []
  const nothing = !!result && fields.length === 0 && !result.cover
  const subtitle = failed ? t('metadata.match.failed', { provider: run.providerName }) : result ? t('metadata.match.from', { provider: run.providerName }) : t('metadata.match.working', { provider: run.providerName })
  const cover = run.candidate.cover_proxy

  return (
    <motion.div
      className="match-scrim"
      initial={{ opacity: 0 }}
      animate={{ opacity: 1 }}
      exit={{ opacity: 0 }}
      transition={{ duration: reduce ? 0 : 0.18 }}
      onMouseDown={(e) => e.target === e.currentTarget && onClose()}
    >
      <motion.div
        ref={root}
        role="dialog"
        aria-modal="true"
        aria-labelledby="match-modal-title"
        aria-describedby="match-modal-sub"
        tabIndex={-1}
        className={`match-modal match-${tone}`}
        onKeyDown={onKey}
        initial={reduce ? { opacity: 0 } : { opacity: 0, y: 28, scale: 0.94 }}
        animate={{ opacity: 1, y: 0, scale: 1 }}
        exit={reduce ? { opacity: 0 } : { opacity: 0, y: 12, scale: 0.97 }}
        transition={reduce ? { duration: 0.12 } : SPRING}
      >
        <div className="match-hero">
          <motion.span
            className="match-cover"
            initial={reduce ? false : { rotate: -5, scale: 0.85 }}
            animate={{ rotate: 0, scale: 1 }}
            transition={{ ...SPRING, delay: 0.06 }}
          >
            {cover && coverOk ? <img src={cover} alt="" onError={() => setCoverOk(false)} /> : null}
            <AnimatePresence>
              {result && (
                <motion.span className="match-badge" aria-hidden="true" initial={reduce ? false : { scale: 0, rotate: -30 }} animate={{ scale: 1, rotate: 0 }} transition={{ type: 'spring', stiffness: 420, damping: 16 }}>
                  <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" strokeWidth="3" strokeLinecap="round" strokeLinejoin="round">
                    <motion.path d="M5 12.5l4.5 4.5L19 7.5" initial={reduce ? false : { pathLength: 0 }} animate={{ pathLength: 1 }} transition={{ duration: 0.35, delay: 0.12 }} />
                  </svg>
                </motion.span>
              )}
              {failed && !result && (
                <motion.span className="match-badge" aria-hidden="true" initial={reduce ? false : { scale: 0 }} animate={{ scale: 1 }} transition={{ type: 'spring', stiffness: 420, damping: 16 }}>!</motion.span>
              )}
            </AnimatePresence>
          </motion.span>
          <h2 id="match-modal-title" className="match-title">{run.candidate.title}</h2>
          <p id="match-modal-sub" className="muted match-sub" aria-live="polite">{subtitle}</p>
        </div>

        <div className="match-track" aria-hidden="true">
          <motion.span className="match-fill" initial={false} animate={{ scaleX: progress }} transition={reduce ? { duration: 0 } : { type: 'spring', stiffness: 120, damping: 20 }} />
        </div>
        <ol className="match-steps">
          {STEPS.map((s, i) => {
            const status = failed && i === 1 ? 'failed' : failed ? (i < 1 ? 'done' : 'todo') : i < active || (result && i === 3) ? 'done' : i === active ? 'active' : 'todo'
            return (
              <li key={s} className={`match-step ${status}`} aria-current={status === 'active' ? 'step' : undefined}>
                <motion.span className="match-dot" animate={status === 'done' ? { scale: [1, 1.25, 1] } : { scale: 1 }} transition={reduce ? { duration: 0 } : { type: 'spring', stiffness: 500, damping: 14 }}>
                  {status === 'done' ? '✓' : status === 'failed' ? '!' : i + 1}
                </motion.span>
                <span className="match-label">{t(`metadata.match.step.${s}`)}</span>
              </li>
            )
          })}
        </ol>

        {state === 'retrying' && !failed && <RetryPanel retryIn={retryIn} detail={showDetails ? detailText : ''} detailsId="match-details" />}
        {failed && <FailedPanel detail={showDetails ? detailText : ''} detailsId="match-details" />}
        {result && (
          <motion.div className="match-result" initial={reduce ? false : { opacity: 0, y: 8 }} animate={{ opacity: 1, y: 0 }} transition={SPRING}>
            {nothing ? (
              <p className="match-summary">{t('metadata.match.nothing')}</p>
            ) : (
              <>
                <p className="match-summary">
                  {[fields.length > 0 ? t('metadata.match.fields', { count: fields.length }) : '', result.cover ? t('metadata.match.cover') : ''].filter(Boolean).join(', ')}
                </p>
                <ul className="match-fields">
                  {result.cover && cover && coverOk && (
                    <li className="match-field has-cover">
                      <img src={cover} alt="" />
                      {t('metadata.edit.cover')}
                    </li>
                  )}
                  {fields.map((f) => (
                    <li key={f} className="match-field">{t(`metadata.edit.field.${f}`)}</li>
                  ))}
                </ul>
              </>
            )}
          </motion.div>
        )}

        <div className={`match-actions${(state === 'retrying' && !failed) || failed ? ' split' : ''}`}>
          {detailText && (
            <span className="match-actions-lead">
              <button type="button" className="match-details-btn" aria-expanded={showDetails} aria-controls="match-details" onClick={() => setShowDetails(!showDetails)}>
                <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.4" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                  <path d="M6 9l6 6 6-6" />
                </svg>
                {t('metadata.match.details')}
              </button>
            </span>
          )}
          {failed ? (
            <>
              <button type="button" className="btn" onClick={onClose}>{t('actions.close')}</button>
              <button type="button" className="btn primary" onClick={onRetry}>{t('metadata.match.retry')}</button>
            </>
          ) : result ? (
            <button type="button" className="btn primary" onClick={onClose} autoFocus>{t('metadata.match.finish')}</button>
          ) : (
            <button type="button" className="btn" onClick={onClose}>{t('metadata.match.background')}</button>
          )}
        </div>
      </motion.div>
    </motion.div>
  )
}

/** Seconds that count down to zero, in step with the clock and re-synced whenever the server reports a new value. */
function useCountdown(seconds: number) {
  const [c, setC] = useState({ seen: seconds, left: seconds, total: Math.max(seconds, 1) })
  // A new value from the server: a bigger one than the local count means a new attempt was scheduled, so the ring starts over.
  if (seconds !== c.seen) setC({ seen: seconds, left: seconds, total: seconds > c.left + 1 ? Math.max(seconds, 1) : Math.max(c.total, seconds, 1) })
  useEffect(() => {
    const id = window.setInterval(() => setC((x) => ({ ...x, left: Math.max(0, x.left - 1) })), 1000)
    return () => window.clearInterval(id)
  }, [])
  return c
}

function RetryPanel({ retryIn, detail, detailsId }: { retryIn: number; detail: string; detailsId: string }) {
  const { t } = useTranslation()
  const { left, total } = useCountdown(retryIn)
  const R = 20
  const C = 2 * Math.PI * R
  return (
    <div className="match-retry">
      <div className="match-retry-row">
        <span className="match-ring" aria-hidden="true">
          <svg viewBox="0 0 48 48" width="48" height="48">
            <circle className="match-ring-bg" cx="24" cy="24" r={R} />
            <circle className="match-ring-fg" cx="24" cy="24" r={R} strokeDasharray={C} strokeDashoffset={C * (1 - Math.min(1, left / total))} />
          </svg>
          <span className="match-ring-num">{left}</span>
        </span>
        <div className="match-retry-text">
          <strong>{t('metadata.match.retrying.title')}</strong>
          <span className="muted small" role="status">
            {t('metadata.match.retrying.in', { count: left })}
          </span>
        </div>
      </div>
      <DetailsBox id={detailsId} text={detail} />
    </div>
  )
}

function FailedPanel({ detail, detailsId }: { detail: string; detailsId: string }) {
  const { t } = useTranslation()
  return (
    <div className="match-retry failed" role="alert">
      <div className="match-retry-row">
        <span className="match-ring fail" aria-hidden="true">!</span>
        <div className="match-retry-text">
          <strong>{t('metadata.match.failedTitle')}</strong>
          <span className="muted small">{t('metadata.match.failedHint')}</span>
        </div>
      </div>
      <DetailsBox id={detailsId} text={detail} />
    </div>
  )
}

/** The technical error in a quiet monospace box; empty (and hidden) until the disclosure is opened. */
function DetailsBox({ id, text }: { id: string; text: string }) {
  return (
    <div id={id} className="match-details" hidden={text === ''}>
      <code>{text}</code>
    </div>
  )
}
