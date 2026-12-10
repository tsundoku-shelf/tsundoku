import { motion, useReducedMotion } from 'motion/react'
import { useCallback, useEffect, useId, useLayoutEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import './summary.css'

/** Paragraphs of a summary: blank lines separate them, single line breaks stay. */
function paragraphs(text: string): string[] {
  return text
    .replace(/\r\n?/g, '\n')
    .split(/\n[ \t]*\n+/)
    .map((p) => p.trim())
    .filter(Boolean)
}

const LINES = 6

/**
 * A summary as plain text with its paragraphs (React escapes it, nothing is parsed as HTML). Long
 * texts are clamped to about six lines (`lines` changes that) with a toggle that only appears when the text overflows;
 * the height animates unless the person prefers reduced motion.
 */
export function Summary({ text, className = '', clamp = true, lines = LINES }: { text: string; className?: string; clamp?: boolean; lines?: number }) {
  const { t } = useTranslation()
  const reduce = useReducedMotion()
  const id = useId()
  const inner = useRef<HTMLDivElement>(null)
  // Expanded for this text; another text starts collapsed again.
  const [openFor, setOpenFor] = useState<string | null>(null)
  const open = openFor === text
  const [size, setSize] = useState<{ full: number; short: number } | null>(null)
  const paras = paragraphs(text)

  const measure = useCallback(() => {
    const el = inner.current
    if (!el) return
    const line = parseFloat(getComputedStyle(el).lineHeight) || 24
    const short = Math.round(line * lines)
    const full = el.offsetHeight
    setSize((s) => (s && s.full === full && s.short === short ? s : { full, short }))
  }, [lines])
  useLayoutEffect(() => { if (clamp) measure() }, [clamp, measure, text])
  useEffect(() => {
    const el = inner.current
    if (!clamp || !el || typeof ResizeObserver === 'undefined') return
    const ro = new ResizeObserver(measure)
    ro.observe(el)
    return () => ro.disconnect()
  }, [clamp, measure])

  const overflows = clamp && !!size && size.full > size.short + 4
  const target = !overflows ? 'auto' : open ? size.full : size.short
  return (
    <div className={`summary ${className}`.trim()}>
      <motion.div
        id={id}
        className={overflows && !open ? 'summary-body clipped' : 'summary-body'}
        initial={false}
        animate={{ height: target }}
        transition={{ duration: reduce ? 0 : 0.28, ease: [0.2, 0.8, 0.2, 1] }}
        onAnimationComplete={() => { if (overflows && open) measure() }}
      >
        <div ref={inner} className="summary-text">
          {paras.map((p, i) => <p key={i}>{p}</p>)}
        </div>
      </motion.div>
      {overflows && (
        <button type="button" className="summary-toggle" aria-expanded={open} aria-controls={id} onClick={() => setOpenFor(open ? null : text)}>
          {t(open ? 'actions.showLess' : 'actions.showMore')}
        </button>
      )}
    </div>
  )
}
