import { useState, type MouseEvent, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { providerName, useCandidateDetails, withDetails, type Candidate, type TargetType } from '../../metadata'
import { ExternalIcon, InfoIcon } from '../icons'
import { Sheet } from '../Sheet'
import { Cover } from '../shelf/Cover'
import { Summary } from '../Summary'

/** A score as a subtle bar with the percentage. */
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

type T = ReturnType<typeof useTranslation>['t']

/** The series count of a candidate as text: "5 Bände" for a series, "Band 2 von 5" for a book. */
function seriesText(t: T, c: Candidate, kind: TargetType) {
  if (kind === 'series' || !c.series) return c.series_count && kind === 'series' ? t('metadata.cand.volumes', { count: c.series_count }) : ''
  if (c.series_index != null) return c.series_count ? t('metadata.cand.volumeOf', { index: num(c.series_index), count: c.series_count }) : t('metadata.cand.volume', { index: num(c.series_index) })
  return c.series_count ? t('metadata.cand.volumes', { count: c.series_count }) : ''
}

function chipsOf(t: T, c: Candidate, kind: TargetType, provider?: string) {
  const chips: string[] = []
  if (c.year) chips.push(String(c.year))
  chips.push(provider ?? providerName(c.provider))
  if (c.format) chips.push(c.format)
  const s = seriesText(t, c, kind)
  if (s) chips.push(s)
  return chips
}

/** Name of a language code in the UI language; unknown codes are shown as they are. */
function languageName(code: string, lang: string) {
  try {
    return new Intl.DisplayNames([lang], { type: 'language' }).of(code) ?? code
  } catch {
    return code
  }
}

const Chips = ({ items }: { items: string[] }) => (
  <span className="cand-chips">
    {items.map((x, i) => <span key={i} className="cand-chip">{x}</span>)}
  </span>
)

/**
 * One compact candidate: cover, title, authors, chips, score, the action and a Details button.
 * A click on the card (not on a button) opens the same details.
 */
export function CandidateRow({ c, kind, targetId, provider, best = false, actions, sheetActions, stacked = false }: {
  c: Candidate
  kind: TargetType
  /** The series or book the candidate is for; the details are asked for in its name. */
  targetId: number
  provider?: string
  best?: boolean
  /** Buttons next to the card. */
  actions: ReactNode
  /** Buttons in the footer of the details; they get a function that closes the details. */
  sheetActions: (close: () => void) => ReactNode
  /** The details open on top of another sheet. */
  stacked?: boolean
}) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const [trigger, setTrigger] = useState<HTMLButtonElement | null>(null)
  const close = () => {
    setOpen(false)
    // The sheet returns focus on its own; this covers a click on the card, which focuses nothing.
    setTimeout(() => trigger?.focus(), 0)
  }
  const onCard = (e: MouseEvent) => {
    // The sheet is a portal, but React events still bubble from it to here.
    if (e.currentTarget.contains(e.target as Node) && !(e.target as HTMLElement).closest('button, a')) setOpen(true)
  }
  const authors = c.authors?.slice(0, 3).join(', ')
  return (
    <div className={best ? 'cand best' : 'cand'} onClick={onCard}>
      <div className="cand-cover">
        <Cover src={c.cover_proxy} title={c.title} />
      </div>
      <div className="cand-main">
        <strong className="cand-title">{c.title}</strong>
        {authors && <span className="cand-authors">{authors}</span>}
        <Chips items={chipsOf(t, c, kind, provider)} />
        <Score value={c.score} />
      </div>
      <div className="cand-act">
        {actions}
        <button ref={setTrigger} type="button" className="btn small cand-details" aria-haspopup="dialog" aria-label={t('metadata.cand.detailsFor', { title: c.title })} onClick={() => setOpen(true)}>
          <InfoIcon />
          {t('metadata.cand.details')}
        </button>
      </div>
      {open && <CandidateSheet c={c} kind={kind} targetId={targetId} provider={provider} stacked={stacked} onClose={close} footer={sheetActions(close)} />}
    </div>
  )
}

/** Everything we know about a candidate, in a sheet. */
export function CandidateSheet({ c: found, kind, targetId, provider, stacked, onClose, footer }: { c: Candidate; kind: TargetType; targetId: number; provider?: string; stacked: boolean; onClose: () => void; footer: ReactNode }) {
  const { t, i18n } = useTranslation()
  // The search list only has an excerpt; the full record arrives while the sheet is open.
  const details = useCandidateDetails(kind, targetId, found)
  const c = withDetails(found, details.data)
  const name = provider ?? providerName(c.provider)
  const alts = (c.alt_titles ?? []).filter((a) => a !== c.title)
  const facts: [string, string][] = []
  if (c.isbns?.length) facts.push([t('metadata.cand.isbn'), c.isbns.join(', ')])
  if (c.publisher) facts.push([t('metadata.cand.publisher'), c.publisher])
  if (c.pages) facts.push([t('metadata.cand.pages'), String(c.pages)])
  if (c.language) facts.push([t('metadata.cand.language'), languageName(c.language, i18n.language)])
  if (c.format) facts.push([t('metadata.cand.format'), c.format])
  if (c.year) facts.push([t('metadata.cand.year'), String(c.year)])
  const s = seriesText(t, c, kind)
  if (c.series && kind === 'book') facts.push([t('metadata.cand.series'), s ? `${c.series} · ${s}` : c.series])
  else if (s) facts.push([t('metadata.cand.series'), s])
  facts.push([t('metadata.cand.provider'), name])
  const safeUrl = c.url && /^https?:\/\//.test(c.url) ? c.url : ''
  return (
    <Sheet open title={c.title} subtitle={name} onClose={onClose} stacked={stacked} className="cand-sheet" footer={footer}>
      <div className="cs-hero">
        <div className="cs-cover">
          <Cover src={c.cover_proxy} title={c.title} />
        </div>
        <div className="cs-head">
          {alts.length > 0 && <p className="cs-alts">{alts.join(' · ')}</p>}
          {c.authors && c.authors.length > 0 && <p className="cs-authors">{c.authors.join(', ')}</p>}
          <Chips items={chipsOf(t, c, kind, provider)} />
          <Score value={c.score} />
        </div>
      </div>
      <dl className="cand-facts cs-facts">
        {facts.map(([k, v]) => (
          <div key={k}>
            <dt>{k}</dt>
            <dd>{v}</dd>
          </div>
        ))}
      </dl>
      {c.summary && (
        <section className={details.isPending ? 'cs-summary loading' : 'cs-summary'} aria-busy={details.isPending}>
          <h3>{t('metadata.cand.summary')}</h3>
          <Summary text={c.summary} clamp={false} />
        </section>
      )}
      {safeUrl && (
        <a href={safeUrl} target="_blank" rel="noopener noreferrer" className="btn cand-link">
          <ExternalIcon />
          {t('metadata.cand.view')}
        </a>
      )}
    </Sheet>
  )
}
