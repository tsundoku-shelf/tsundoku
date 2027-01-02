import { motion, useReducedMotion } from 'motion/react'
import { Fragment, useId, useMemo, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, type To } from 'react-router'
import type { Book } from '../api/books'
import { formatRelease, formatSize } from '../api/requests'
import { AuthorList } from './authors/AuthorLink'
import { PencilIcon } from './icons'
import { OfflineButton } from './OfflineButton'
import { NarrationButton } from './NarrationButton'
import { useMarkRead } from './readState'
import { OnBoardButton } from './boards/OnBoardButton'
import { volumeCaption, type BoardRef } from './boards/logic'
import { ActionMenu } from './ActionMenu'
import { HeadCard, HeadProgress } from './HeadCard'
import { Cover } from './shelf/Cover'
import { volumeNumber } from './shelf/entries'
import { shortVolumeTitle, volumeDisplayTitle } from './shelf/volumeTitle'
import { neighbours } from './bookMeta'
import { BookManage } from './BookManage'
import { Summary } from './Summary'
import { useMediaQuery } from '../lib/useMediaQuery'

/** Facts in the strip of the medium layout, in this order (the rest is behind "All details"). */
const STRIP_KEYS = ['released', 'pages', 'format', 'size', 'language']
/** Phones and the wide layout (keep in sync with head.css). */
const PHONE_QUERY = '(max-width: 720px)'
const WIDE_QUERY = '(min-width: 1200px)'

/** Language code ("en") as a name in the UI language; unknown codes are shown as they are. */
function languageName(code: string, lang: string) {
  try {
    return new Intl.DisplayNames([lang], { type: 'language' }).of(code) ?? code
  } catch {
    return code
  }
}

/** Read / Continue / Read again, whichever fits the progress. */
export function ReadButton({ book }: { book: Book }) {
  const { t } = useTranslation()
  const percent = book.progress?.percent ?? 0
  const finished = percent >= 0.999
  const started = percent > 0 && !finished
  return (
    <Link to={`/read/${book.id}`} className="btn primary">
      <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
        <path d="M3 6c3-1 6-1 9 1 3-2 6-2 9-1v12c-3-1-6-1-9 1-3-2-6-2-9-1zM12 7v12" />
      </svg>
      {t(started ? 'book.resume' : finished ? 'book.again' : 'book.read')}
    </Link>
  )
}

/**
 * Toggle between read and unread. The check mark in the circle draws itself in when the book becomes read.
 * The short label is shown on phones in page headers (see .lbl-short); the full one is the accessible name.
 */
export function ReadToggle({ book, menu = false }: { book: Book; /** A menu item for ActionMenu. */ menu?: boolean }) {
  const { t } = useTranslation()
  const reduce = useReducedMotion()
  const mark = useMarkRead(book)
  const finished = (book.progress?.percent ?? 0) >= 0.999
  const label = t(finished ? 'book.markUnread' : 'book.markRead')
  return (
    <button type="button" {...(menu ? { role: 'menuitem' } : { 'aria-pressed': finished })} className={menu ? 'menuitem' : 'btn'} aria-label={label} disabled={mark.isPending} onClick={() => mark.mutate(!finished)}>
      <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
        <circle cx="12" cy="12" r="9" />
        <motion.path
          d="M7.5 12.5l3 3 6-6.5"
          initial={false}
          animate={{ pathLength: finished ? 1 : 0, opacity: finished ? 1 : 0 }}
          transition={reduce ? { duration: 0 } : { pathLength: { duration: 0.28, ease: [0.3, 0.7, 0.3, 1] }, opacity: { duration: 0.08 } }}
        />
      </svg>
      {menu ? label : <><span className="lbl-long">{label}</span><span className="lbl-short">{t(finished ? 'book.markUnreadShort' : 'book.markReadShort')}</span></>}
    </button>
  )
}

/**
 * Detail of one volume or book: cover, summary, genres, progress, facts and the neighbouring volumes.
 * On the page the actions live in the page header; in the series page (`variant="card"`) it is a head card like the
 * one of the series: facts in a row, progress and neighbours in the toolbar, the rare actions in the "⋯" menu.
 */
export function BookDetail({
  book,
  siblings,
  variant,
  volumeTo,
  replace = false,
  onEdit,
  onClose,
  manage = false,
  banner,
  knownTitle,
  boardItem,
}: {
  book: Book
  /** The volumes of the series in order; empty for a standalone book. */
  siblings: Book[]
  variant: 'page' | 'card'
  /** Link target of another volume. */
  volumeTo: (b: Book) => To
  /** Switch volumes without a new history entry. */
  replace?: boolean
  /** Opens the metadata editor; only given to librarians. */
  onEdit?: () => void
  /** Card only: back to the series. */
  onClose?: () => void
  /** Shows the series and delete actions; only given to librarians. */
  manage?: boolean
  /** Card only: the picture behind the head card (the one of the series). */
  banner?: ReactNode
  /** The title providers know for this volume: shown where the book's own title is empty or only a volume label. */
  knownTitle?: string | null
  /** Card only: what "Add to a board" puts on the board where that is not the volume (a one-shot: its series). */
  boardItem?: { ref: BoardRef; title: string }
}) {
  const { t, i18n } = useTranslation()
  const lang = i18n.language
  const reduce = useReducedMotion()
  const { prev, next } = useMemo(() => neighbours(siblings, book.id), [siblings, book.id])
  const percent = book.progress?.percent ?? 0
  const number = volumeNumber(book.number)
  const shownTitle = shortVolumeTitle(book.title, book.series_title, book.number) === null ? volumeDisplayTitle(book.title, book.series_title, knownTitle, book.number) ?? book.title : book.title
  // Each person once (a writer who also draws is listed twice), as links to their page.
  const people = book.authors.filter((a, i) => book.authors.findIndex((o) => o.id === a.id) === i)
  const authors = people.length > 0 ? <AuthorList people={people} /> : null
  const inCard = variant === 'card'

  const facts: { key: string; label: string; value: ReactNode }[] = []
  if (book.series_id !== null && book.series_title && !inCard) {
    facts.push({
      key: 'series', label: t('book.fact.series'),
      value: <Link to={`/series/${book.series_id}`}>{number ? `${book.series_title} · ${t('book.volume', { n: number })}` : book.series_title}</Link>,
    })
  }
  // In the card the authors are part of the meta line.
  if (authors && !inCard) facts.push({ key: 'authors', label: t('book.fact.authors'), value: authors })
  if (book.publisher) facts.push({ key: 'publisher', label: t('book.fact.publisher'), value: book.publisher })
  const released = book.release_date ? formatRelease(book.release_date, lang) : book.year ? String(book.year) : ''
  if (released) facts.push({ key: 'released', label: t('book.fact.released'), value: released })
  if (book.page_count) facts.push({ key: 'pages', label: t('book.fact.pages'), value: book.page_count_estimated ? t('book.fact.pagesEstimate', { count: book.page_count }) : String(book.page_count) })
  if (book.format) facts.push({ key: 'format', label: t('book.fact.format'), value: book.format.toUpperCase() })
  if (book.size_bytes) facts.push({ key: 'size', label: t('book.fact.size'), value: formatSize(book.size_bytes, lang) })
  if (book.isbn) facts.push({ key: 'isbn', label: t('book.fact.isbn'), value: book.isbn })
  if (book.language) facts.push({ key: 'language', label: t('book.fact.language'), value: languageName(book.language, lang) })
  if (book.age_rating) facts.push({ key: 'ageRating', label: t('book.fact.ageRating'), value: book.age_rating })

  // Wide: datasheet column; medium: strip plus panel; phone: panel from a toggle in the toolbar.
  const wide = useMediaQuery(WIDE_QUERY)
  const phone = useMediaQuery(PHONE_QUERY)
  const [openFor, setOpenFor] = useState<number | null>(null)
  const open = openFor === book.id
  const panelId = useId()
  const strip = facts.filter((f) => STRIP_KEYS.includes(f.key)).sort((a, b) => STRIP_KEYS.indexOf(a.key) - STRIP_KEYS.indexOf(b.key))
  const toggle = () => setOpenFor(open ? null : book.id)

  const summary = book.summary?.trim()
  const genres = book.genres ?? []
  const pct = Math.min(100, Math.round(percent * 100))

  const progress = percent > 0 && (
    <div className="book-progress" role="group" aria-label={t('book.progressLabel')}>
      <span className="bar" aria-hidden="true">
        <span style={{ width: `${pct}%` }} />
      </span>
      <span className="small muted">{t('book.progress', { percent: pct })}</span>
    </div>
  )
  const about = (
    <>
      {summary ? <Summary className="series-summary" text={summary} /> : <p className="series-summary muted small">{t('book.noDescription')}</p>}
      {genres.length > 0 && (
        <ul className="chips series-chips">
          {genres.map((g) => (
            <li key={g} className="chip">
              {g}
            </li>
          ))}
        </ul>
      )}
    </>
  )
  const factList = (
    <dl className="series-facts">
      {facts.map((f) => (
        <div key={f.label} className="series-fact">
          <dt>{f.label}</dt>
          <dd>{f.value}</dd>
        </div>
      ))}
    </dl>
  )
  const navLinks = (
    <>
      {prev ? (
        <Link to={volumeTo(prev)} replace={replace} className="btn" aria-label={t('book.prevAria', { title: prev.title })}>
          ‹ {volumeNumber(prev.number) ? t('book.prev', { n: volumeNumber(prev.number) }) : prev.title}
        </Link>
      ) : null}
      {next && (
        <Link to={volumeTo(next)} replace={replace} className="btn book-next" aria-label={t('book.nextAria', { title: next.title })}>
          {volumeNumber(next.number) ? t('book.next', { n: volumeNumber(next.number) }) : next.title} ›
        </Link>
      )}
    </>
  )
  const nav = (prev || next) && (
    <nav className="book-nav" aria-label={t('book.volumeNav')}>
      {navLinks}
    </nav>
  )
  // Pulled off the shelf: a short spring from slightly smaller and lower to rest.
  const cover = (
    <motion.span
      key={book.id}
      className={inCard ? 'head-cover' : 'book-cover'}
      initial={reduce ? false : { scale: 0.96, y: 14 }}
      animate={{ scale: 1, y: 0 }}
      transition={{ type: 'spring', stiffness: 260, damping: 24, mass: 0.9 }}
    >
      <Cover src={book.cover_url} title={book.title} />
    </motion.span>
  )

  if (inCard) {
    const showSheet = wide && facts.length > 0
    const showStrip = !wide && !phone && strip.length > 0
    const showToggle = phone && facts.length > 0
    const moreFacts = !wide && !phone && facts.length > strip.length
    const showPanel = open && !wide && ((phone && facts.length > 0) || moreFacts)
    // Cells of the datasheet: remember the column of each one (the ISBN spans both).
    let col = 0
    let row = 0
    // The ISBN goes last, so it does not leave a half-empty row in the middle.
    const sheet = [...facts.filter((f) => f.key !== 'isbn'), ...facts.filter((f) => f.key === 'isbn')].map((f) => {
      const span = f.key === 'isbn'
      if (span && col === 1) {
        col = 0
        row++
      }
      const cell = { f, className: [span && 'wide', !span && col === 1 && 'right', row === 0 && 'first'].filter(Boolean).join(' ') }
      if (span || col === 1) {
        col = 0
        row++
      } else col = 1
      return cell
    })
    const finished = percent >= 0.999
    const meta = [book.series_title, number && t('book.volume', { n: number }), authors].filter(Boolean)
    return (
      <HeadCard
        label={t('book.about')}
        banner={banner}
        cover={cover}
        kicker={
          <>
            {onClose && (
              <button type="button" className="btn icon back" aria-label={t('book.backToSeries')} title={t('book.backToSeries')} onClick={onClose}>
                <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                  <path d="M15 18l-6-6 6-6" />
                </svg>
              </button>
            )}
            <span className="page-meta">
              {meta.map((part, i) => (
                <Fragment key={i}>
                  {i > 0 && ' · '}
                  {part}
                </Fragment>
              ))}
            </span>
          </>
        }
        title={<h2 className="hero-title vol">{shownTitle}</h2>}
        body={
          <>
            {summary ? <Summary className="hero-summary" text={summary} lines={3} /> : <p className="hero-summary muted small">{t('book.noDescription')}</p>}
            {genres.length > 0 && (
              <ul className="chips hero-chips">
                {genres.map((g) => (
                  <li key={g} className="chip">
                    {g}
                  </li>
                ))}
              </ul>
            )}
            {showStrip && (
              <div className="head-strip">
                <dl>
                  {strip.map((f) => (
                    <div key={f.key}>
                      <dt>{f.label}</dt>
                      <dd>{f.value}</dd>
                    </div>
                  ))}
                </dl>
                {moreFacts && (
                  <button type="button" className="head-more" aria-expanded={open} aria-controls={panelId} onClick={toggle}>
                    {t('book.allDetails')}
                  </button>
                )}
              </div>
            )}
          </>
        }
        aside={
          showSheet ? (
            <dl className="head-sheet">
              {sheet.map(({ f, className }) => (
                <div key={f.key} className={className || undefined}>
                  <dt>{f.label}</dt>
                  <dd>{f.value}</dd>
                </div>
              ))}
            </dl>
          ) : undefined
        }
        panel={
          showPanel ? (
            <dl className="head-panel" id={panelId} aria-label={t('book.detailsLabel')}>
              {facts.map((f) => (
                <div key={f.key} className={f.key === 'isbn' ? 'wide' : undefined}>
                  <dt>{f.label}</dt>
                  <dd>{f.value}</dd>
                </div>
              ))}
            </dl>
          ) : undefined
        }
        bar={
          <>
            <HeadProgress text={finished ? t('book.finished') : percent > 0 ? t('book.progress', { percent: pct }) : t('book.unread')} percent={pct} label={t('book.progressLabel')} />
            {(prev || next || showToggle) && <span className="head-div" aria-hidden="true" />}
            {(prev || next || showToggle) && (
              <nav className="head-nav" aria-label={t('book.volumeNav')}>
                {navLinks}
                {showToggle && (
                  <button type="button" className="btn head-toggle" aria-expanded={open} aria-controls={panelId} onClick={toggle}>
                    {t('book.details')}
                    <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.5" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                      <path d="M6 9l6 6 6-6" />
                    </svg>
                  </button>
                )}
              </nav>
            )}
            <div className="head-actions">
              <ActionMenu label={t('actions.moreActions')}>
                <ReadToggle book={book} menu />
                <NarrationButton key={`n${book.id}`} book={book} menu />
                <OfflineButton key={`o${book.id}`} book={book} menu />
                {manage && <BookManage book={book} menu />}
              </ActionMenu>
              {onEdit && (
                <button type="button" className="btn edit" aria-label={t('book.edit')} title={t('book.edit')} onClick={onEdit}>
                  <PencilIcon />
                  <span className="head-edit-lbl">{t('actions.edit')}</span>
                </button>
              )}
              <ReadButton book={book} />
              <OnBoardButton item={boardItem?.ref ?? { type: 'book', id: book.id }} title={boardItem?.title ?? volumeCaption(book)} />
            </div>
          </>
        }
      />
    )
  }
  return (
    <section className="series-card book-card" aria-label={t('book.about')}>
      {cover}
      <div className="book-about series-text">{about}</div>
      <div className="book-meta series-text">
        {progress}
        {factList}
        {manage && <BookManage book={book} />}
      </div>
      {nav}
    </section>
  )
}
