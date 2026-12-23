import { useId, useState, type MouseEvent, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { providerName, useCandidateDetails, withDetails, type Candidate, type CandidateVolume, type MatchReason, type TargetType } from '../../api/metadata'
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

const MARKS = { match: '✓', partial: '~', mismatch: '✗' } as const

/** Why a hit scored as it did: one small chip per signal, e.g. "Titel ✓", "Sprache ✗", "Bände ~". */
function Reasons({ reasons }: { reasons?: MatchReason[] }) {
  const { t } = useTranslation()
  if (!reasons?.length) return null
  return (
    <ul className="cand-reasons" aria-label={t('metadata.cand.reasons')}>
      {reasons.map((r) => {
        const label = t('metadata.cand.reasonLabel', { signal: t(`metadata.cand.reason.${r.signal}`), verdict: t(`metadata.cand.verdict.${r.verdict}`) })
        return (
          <li key={r.signal} className={`cand-chip reason ${r.verdict}`} title={label} aria-label={label}>
            <span aria-hidden="true">{t(`metadata.cand.reason.${r.signal}`)} {MARKS[r.verdict]}</span>
          </li>
        )
      })}
    </ul>
  )
}

const SEGMENTS = 5

/** How complete the provider's record is, as a label with five small segments. Not part of the match. */
function Completeness({ value }: { value: number }) {
  const { t } = useTranslation()
  const pct = Math.round(value * 100)
  const on = Math.round(value * SEGMENTS)
  return (
    <span className="comp-row" role="img" aria-label={t('metadata.cand.completenessLabel', { percent: pct })} title={t('metadata.cand.completenessLabel', { percent: pct })}>
      <span className="comp-label" aria-hidden="true">{t('metadata.cand.completeness')}</span>
      <span className="comp" aria-hidden="true">
        {Array.from({ length: SEGMENTS }, (_, i) => <span key={i} className={i < on ? 'on' : undefined} />)}
      </span>
    </span>
  )
}

/** The match bar, with the completeness next to it where the hit has one. */
function Metrics({ c }: { c: Candidate }) {
  return (
    <span className="cand-metrics">
      <Score value={c.score} />
      {c.rank != null && c.completeness != null && <Completeness value={c.completeness} />}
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

/** A chip: plain text, or with a hover/screen reader text and a marker class (the language tag). */
type ChipItem = string | { text: string; label: string; cls: string }

function chipsOf(t: T, c: Candidate, kind: TargetType, provider: string | undefined, lang: string, preferred?: string): ChipItem[] {
  const chips: ChipItem[] = []
  if (c.year) chips.push(String(c.year))
  const code = (c.language ?? '').toLowerCase()
  if (code) {
    const match = !!preferred && code === preferred.toLowerCase()
    const name = languageName(code, lang)
    chips.push({
      text: code.toUpperCase(),
      label: t(match ? 'metadata.cand.languageMatch' : 'metadata.cand.languageTag', { name }),
      cls: match ? 'cand-lang match' : 'cand-lang',
    })
  }
  if (c.publisher) chips.push(c.publisher)
  chips.push(provider ?? providerName(c.provider))
  if (kind === 'series' && c.status) chips.push(t(`metadata.cand.status.${c.status}`, { defaultValue: c.status }))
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

const Chips = ({ items }: { items: ChipItem[] }) => (
  <span className="cand-chips">
    {items.map((x, i) =>
      typeof x === 'string'
        ? <span key={i} className="cand-chip">{x}</span>
        : <span key={i} className={`cand-chip ${x.cls}`} title={x.label} aria-label={x.label} role="img">{x.text}</span>)}
  </span>
)

/**
 * One compact candidate: cover, title, authors, chips, score, the action and a Details button.
 * A click on the card (not on a button) opens the same details.
 */
export function CandidateRow({ c: found, kind, targetId, provider, preferredLanguage, best = false, actions, sheetActions, stacked = false, prefetch = false }: {
  c: Candidate
  kind: TargetType
  /** The series or book the candidate is for; the details are asked for in its name. */
  targetId: number
  provider?: string
  /** Language (ISO 639-1) the search ranks for; a hit in it gets a highlighted language tag. */
  preferredLanguage?: string
  best?: boolean
  /** Buttons next to the card. */
  actions: ReactNode
  /** Buttons in the footer of the details; they get a function that closes the details. */
  sheetActions: (close: () => void) => ReactNode
  /** The details open on top of another sheet. */
  stacked?: boolean
  /** Fetch the full record in the background, so count, status and author show without opening it. */
  prefetch?: boolean
}) {
  const { t, i18n } = useTranslation()
  const lang = i18n.resolvedLanguage ?? i18n.language
  const details = useCandidateDetails(kind, targetId, found, prefetch)
  // Only the facts of the row come from the details; the search excerpt stays until the sheet opens.
  const c = prefetch && details.data ? withDetails(found, { ...details.data, summary: undefined, cover_url: undefined, cover_proxy: undefined, cover_sig: undefined, alt_titles: undefined } as Candidate) : found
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
        <Chips items={chipsOf(t, c, kind, provider, lang, preferredLanguage)} />
        <Reasons reasons={c.reasons} />
        <Metrics c={c} />
      </div>
      <div className="cand-act">
        {actions}
        <button ref={setTrigger} type="button" className="btn small cand-details" aria-haspopup="dialog" aria-label={t('metadata.cand.detailsFor', { title: c.title })} onClick={() => setOpen(true)}>
          <InfoIcon />
          {t('metadata.cand.details')}
        </button>
      </div>
      {open && <CandidateSheet c={c} kind={kind} targetId={targetId} provider={provider} preferredLanguage={preferredLanguage} stacked={stacked} onClose={close} footer={sheetActions(close)} />}
    </div>
  )
}

/** Everything we know about a candidate, in a sheet. */
export function CandidateSheet({ c: found, kind, targetId, provider, preferredLanguage, stacked, onClose, footer }: { c: Candidate; kind: TargetType; targetId: number; provider?: string; preferredLanguage?: string; stacked: boolean; onClose: () => void; footer: ReactNode }) {
  const { t, i18n } = useTranslation()
  // The search list only has an excerpt; the full record arrives while the sheet is open.
  const details = useCandidateDetails(kind, targetId, found)
  const c = withDetails(found, details.data)
  const name = provider ?? providerName(c.provider)
  const alts = (c.alt_titles ?? []).filter((a) => a !== c.title)
  const facts: [string, string][] = []
  if (kind === 'series') {
    if (c.authors?.length) facts.push([t('metadata.cand.author', { count: c.authors.length }), c.authors.join(', ')])
    if (c.series_count) facts.push([t('metadata.cand.volumesLabel'), String(c.series_count)])
    if (c.status) facts.push([t('metadata.cand.statusLabel'), t(`metadata.cand.status.${c.status}`, { defaultValue: c.status })])
  }
  if (c.isbns?.length) facts.push([t('metadata.cand.isbn'), c.isbns.join(', ')])
  if (c.publisher) facts.push([t('metadata.cand.publisher'), c.publisher])
  if (c.pages) facts.push([t('metadata.cand.pages'), String(c.pages)])
  if (c.language) facts.push([t('metadata.cand.language'), languageName(c.language, i18n.language)])
  if (c.format) facts.push([t('metadata.cand.format'), c.format])
  if (c.year) facts.push([t('metadata.cand.year'), String(c.year)])
  const s = seriesText(t, c, kind)
  if (c.series && kind === 'book') facts.push([t('metadata.cand.series'), s ? `${c.series} · ${s}` : c.series])
  else if (s && kind !== 'series') facts.push([t('metadata.cand.series'), s])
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
          <Chips items={chipsOf(t, c, kind, provider, i18n.resolvedLanguage ?? i18n.language, preferredLanguage)} />
          <Reasons reasons={c.reasons} />
          <Metrics c={c} />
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
      {kind === 'series' && <VolumeList volumes={c.volumes} loading={details.isPending} />}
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

/** Volumes shown at first; longer lists fold. */
const FOLDED = 8

const volNum = (n: number) => String(Math.round(n * 100) / 100)

/** The volumes of a series candidate: number, title and year, folded after a few. */
function VolumeList({ volumes, loading }: { volumes?: CandidateVolume[]; loading: boolean }) {
  const { t } = useTranslation()
  const [all, setAll] = useState(false)
  const id = useId()
  if (!volumes?.length) {
    return loading ? <section className="cs-volumes loading" aria-busy="true"><h3>{t('metadata.cand.volumeList')}</h3><div className="cs-vol-skel" /></section> : null
  }
  const shown = all ? volumes : volumes.slice(0, FOLDED)
  return (
    <section className="cs-volumes">
      <h3>{t('metadata.cand.volumeList')}</h3>
      <ol id={id} className="cs-vol-list">
        {shown.map((v, i) => (
          <li key={i}>
            <span className="cs-vol-num">{volNum(v.number)}</span>
            <span className="cs-vol-title">{v.title || t('metadata.cand.volume', { index: volNum(v.number) })}</span>
            {v.year ? <span className="cs-vol-year">{v.year}</span> : null}
          </li>
        ))}
      </ol>
      {volumes.length > FOLDED && (
        <button type="button" className="link" aria-expanded={all} aria-controls={id} onClick={() => setAll(!all)}>
          {all ? t('metadata.cand.fewerVolumes') : t('metadata.cand.allVolumes', { count: volumes.length })}
        </button>
      )}
    </section>
  )
}
