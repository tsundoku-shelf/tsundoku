import { useLayoutEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { providerName, type Candidate, type TargetType } from '../../metadata'

/** A score as a subtle bar with the percentage for screen readers. */
export function Score({ value }: { value: number }) {
  const { t } = useTranslation()
  const pct = Math.round(value * 100)
  return (
    <span className="score-row">
      <span className="score" role="img" aria-label={t('metadata.identify.score', { percent: pct })} title={`${pct} %`}>
        <span style={{ width: `${pct}%` }} />
      </span>
      <span className="score-num" aria-hidden="true">{pct} %</span>
    </span>
  )
}

const num = (n: number) => String(Math.round(n * 100) / 100)

/** The summary is clamped to three lines; "More" lets it grow with a height transition. */
function Summary({ text }: { text: string }) {
  const { t } = useTranslation()
  const ref = useRef<HTMLParagraphElement>(null)
  const [open, setOpen] = useState(false)
  const [h, setH] = useState<{ small: number; full: number } | null>(null)
  useLayoutEffect(() => {
    const el = ref.current
    if (!el) return
    const measure = () => {
      const line = parseFloat(getComputedStyle(el).lineHeight) || 19
      const small = Math.round(line * 3)
      setH({ small, full: el.scrollHeight })
    }
    measure()
    const ro = new ResizeObserver(measure)
    ro.observe(el)
    return () => ro.disconnect()
  }, [text])
  const long = !!h && h.full > h.small + 2
  const style = h && long ? { height: open ? h.full : h.small } : undefined
  return (
    <div className="cand-sum">
      <p ref={ref} className={`cand-summary${long && !open ? ' clamped' : ''}`} style={style}>{text}</p>
      {long && (
        <button type="button" className="link small" aria-expanded={open} onClick={() => setOpen(!open)}>
          {t(open ? 'metadata.cand.less' : 'metadata.cand.more')}
        </button>
      )}
    </div>
  )
}

/** Name of a language code in the UI language; unknown codes are shown as they are. */
function languageName(code: string, lang: string) {
  try {
    return new Intl.DisplayNames([lang], { type: 'language' }).of(code) ?? code
  } catch {
    return code
  }
}

/**
 * Everything we know about a search hit: title, other titles, authors, year, provider, format,
 * series, score, ISBNs, publisher, pages, language, an expandable summary and a link to the entry.
 */
export function CandidateDetails({ c, kind, provider }: { c: Candidate; kind: TargetType; provider?: string }) {
  const { t, i18n } = useTranslation()
  const alts = (c.alt_titles ?? []).filter((a) => a !== c.title)
  const chips: string[] = []
  if (c.year) chips.push(String(c.year))
  chips.push(provider ?? providerName(c.provider))
  if (c.format) chips.push(c.format)
  if (kind === 'series' && c.series_count) chips.push(t('metadata.cand.volumes', { count: c.series_count }))
  let series = ''
  if (kind === 'book' && c.series) {
    series = c.series
    if (c.series_index != null) series += ' · ' + (c.series_count ? t('metadata.cand.volumeOf', { index: num(c.series_index), count: c.series_count }) : t('metadata.cand.volume', { index: num(c.series_index) }))
    else if (c.series_count) series += ' · ' + t('metadata.cand.volumes', { count: c.series_count })
  }
  const facts: [string, string][] = []
  if (c.isbns?.length) facts.push([t('metadata.cand.isbn'), c.isbns.slice(0, 3).join(', ')])
  if (c.publisher) facts.push([t('metadata.cand.publisher'), c.publisher])
  if (c.pages) facts.push([t('metadata.cand.pages'), String(c.pages)])
  if (c.language) facts.push([t('metadata.cand.language'), languageName(c.language, i18n.language)])
  const safeUrl = c.url && /^https?:\/\//.test(c.url) ? c.url : ''
  return (
    <div className="cand-body">
      <div className="cand-cols">
        <div className="cand-main">
          <strong className="cand-title">{c.title}</strong>
          {alts.length > 0 && <span className="cand-alts" title={alts.join(' · ')}>{alts.join(' · ')}</span>}
          {c.authors && c.authors.length > 0 && <span className="cand-authors">{c.authors.slice(0, 4).join(', ')}</span>}
          <span className="cand-chips">
            {chips.map((x, i) => <span key={i} className="cand-chip">{x}</span>)}
          </span>
          {series && <span className="cand-series">{series}</span>}
          <Score value={c.score} />
        </div>
        {(facts.length > 0 || c.summary || safeUrl) && (
          <div className="cand-detail">
            {facts.length > 0 && (
              <dl className="cand-facts">
                {facts.map(([k, v]) => (
                  <div key={k}>
                    <dt>{k}</dt>
                    <dd>{v}</dd>
                  </div>
                ))}
              </dl>
            )}
            {c.summary && <Summary text={c.summary} />}
            {safeUrl && (
              <a href={safeUrl} target="_blank" rel="noopener noreferrer" className="cand-link small">
                {t('metadata.cand.view')}
              </a>
            )}
          </div>
        )}
      </div>
    </div>
  )
}
