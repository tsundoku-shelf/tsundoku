import { useQuery } from '@tanstack/react-query'
import { useCallback, useLayoutEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate, useParams } from 'react-router'
import { ApiError } from '../api/client'
import { atLeast, useAuth } from '../auth'
import { PencilIcon } from '../components/icons'
import { AuthorEditSheet } from '../components/authors/AuthorEditSheet'
import { AuthorMergeSheet } from '../components/authors/AuthorMergeSheet'
import { PortraitSheet } from '../components/authors/PortraitSheet'
import { authorQuery, lifeYears, shownName, type AuthorDetail, type AuthorPageData } from '../components/authors/authors'
import { Monogram } from '../components/authors/Monogram'
import { fitItem, itemKey, itemSize, libraryEntry, type LibraryItem } from '../components/shelf/entries'
import { useQuickRead } from '../components/quickRead'
import { VirtualShelves, type ShelfSection } from '../components/shelf/VirtualShelves'
import { BackButton } from './BackButton'
import { LoadError } from '../components/LoadError'

/** The picture behind the hero: the cover of their first work. */
function pictureOf(items: LibraryItem[] | undefined): string {
  const first = items?.[0]
  if (!first) return ''
  return first.type === 'series' ? first.series.volume_covers?.find(Boolean) || first.series.cover_url : first.book.cover_url
}

/** A date from an author.nfo ("1948", "1948-05", "1948-05-17") in the reader's language; anything else as it is. */
function formatDate(s: string, lang: string): string {
  const m = /^(\d{4})(?:-(\d{2})(?:-(\d{2}))?)?$/.exec(s.trim())
  if (!m) return s.trim()
  const [, y, mo, d] = m
  const date = new Date(Date.UTC(Number(y), mo ? Number(mo) - 1 : 0, d ? Number(d) : 1))
  if (Number.isNaN(date.getTime())) return s.trim()
  const opts: Intl.DateTimeFormatOptions = d ? { dateStyle: 'long', timeZone: 'UTC' } : mo ? { year: 'numeric', month: 'long', timeZone: 'UTC' } : { year: 'numeric', timeZone: 'UTC' }
  return new Intl.DateTimeFormat(lang, opts).format(date)
}

/** "Funke, Cornelia" for "Cornelia Funke" is the default and not worth a hint; a sort name that differs in more than the order is. */
function sortHint(a: AuthorDetail): string {
  const words = (s: string) => s.toLocaleLowerCase().split(/[\s,]+/).filter(Boolean).sort().join(' ')
  return words(a.sort_name) === words(a.name) ? '' : a.sort_name
}

/** Biography clamped to five lines, with a toggle where it is longer. */
function Biography({ text }: { text: string }) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const [clipped, setClipped] = useState(false)
  const el = useRef<HTMLParagraphElement>(null)
  useLayoutEffect(() => {
    const p = el.current
    if (!p) return
    const measure = () => {
      if (!open) setClipped(p.scrollHeight > p.clientHeight + 1)
    }
    measure()
    const ro = new ResizeObserver(measure)
    ro.observe(p)
    return () => ro.disconnect()
  }, [text, open])
  return (
    <div className="au-bio">
      <p ref={el} className={`hero-summary au-bio-text${open ? ' open' : ''}`} id="au-bio">
        {text}
      </p>
      {(clipped || open) && (
        <button type="button" className="btn au-more" aria-expanded={open} aria-controls="au-bio" onClick={() => setOpen(!open)}>
          {open ? t('authors.less') : t('authors.more')}
        </button>
      )}
    </div>
  )
}

function Hero({ author, items, total }: { author: AuthorDetail; items: LibraryItem[]; total: { series: number; books: number } }) {
  const { t, i18n } = useTranslation()
  const picture = pictureOf(items)
  const [failed, setFailed] = useState<string | null>(null)
  const hint = sortHint(author)
  const isLibrarian = atLeast(useAuth().data?.user?.role, 'librarian')
  const canEdit = isLibrarian && author.can_edit
  const [sheet, setSheet] = useState(false)
  const [dialog, setDialog] = useState<'edit' | 'merge' | null>(null)
  const bits = [author.born && t('authors.born', { date: formatDate(author.born, i18n.language) }), author.died && t('authors.died', { date: formatDate(author.died, i18n.language) })].filter(Boolean).join(' · ')
  const site = /^https?:\/\//i.test(author.website ?? '') ? author.website! : ''
  const host = site ? new URL(site).hostname.replace(/^www\./, '') : ''
  return (
    <section className="series-hero au-hero" aria-label={t('authors.about', { name: shownName(author) })}>
      {picture && failed !== picture && (
        <>
          <span className="hero-bg" aria-hidden="true">
            <img src={picture} alt="" decoding="async" onError={() => setFailed(picture)} />
          </span>
          <span className="hero-veil" aria-hidden="true" />
        </>
      )}
      <div className="au-hero-portrait">
        <Monogram name={author.name} sortName={author.sort_name} portrait={author.portrait_url} years={lifeYears(author.born, author.died)} className="au-hero-plate" />
        {canEdit && (
          <button type="button" className="btn au-portrait-edit" aria-label={t('authors.portrait.edit')} title={t('authors.portrait.edit')} onClick={() => setSheet(true)}>
            <PencilIcon />
          </button>
        )}
      </div>
      {sheet && <PortraitSheet author={author} onClose={() => setSheet(false)} />}
      {dialog === 'edit' && <AuthorEditSheet author={author} onClose={() => setDialog(null)} />}
      {dialog === 'merge' && <AuthorMergeSheet author={author} onClose={() => setDialog(null)} />}
      <div className="hero-text">
        <div className="hero-kicker">
          <span className="page-meta">
            {[total.series > 0 && t('library.series', { count: total.series }), total.books > 0 && t('library.volumes', { count: total.books })].filter(Boolean).join(' · ')}
          </span>
        </div>
        <h1 className="hero-title au-title">{shownName(author)}</h1>
        {(hint || bits) && (
          <p className="au-life">
            {bits && <span>{bits}</span>}
            {hint && <span className="muted">{t('authors.sortedAs', { name: hint })}</span>}
          </p>
        )}
        {author.biography?.trim() ? <Biography text={author.biography.trim()} /> : <p className="hero-summary muted small">{t('authors.noBio')}</p>}
        {(author.roles.length > 0 || site || isLibrarian) && (
          <div className="au-meta">
            <ul className="chips hero-chips">
              {author.roles.map((r) => (
                <li key={r} className="chip accent">
                  {t(`metadata.edit.role.${r}`, { defaultValue: r })}
                </li>
              ))}
            </ul>
            {isLibrarian && !author.can_edit && <p className="muted au-locked">{t('authors.sharedLocked')}</p>}
            {canEdit && (
              <span className="au-actions">
                <button type="button" className="btn au-site" onClick={() => setDialog('edit')}>
                  <PencilIcon />
                  {t('authors.edit.action')}
                </button>
                <button type="button" className="btn au-site" onClick={() => setDialog('merge')}>
                  {t('authors.merge.action')}
                </button>
              </span>
            )}
            {site && (
              <a className="btn au-site" href={site} target="_blank" rel="noopener noreferrer">
                {t('authors.website')}
                <span className="au-host">{host}</span>
              </a>
            )}
          </div>
        )}
      </div>
    </section>
  )
}

/** One author: who they are, then everything of theirs the reader may see on shelves (a section per library when they
 * are in several). Opening a volume leads to its detail page, as in the library. */
export default function AuthorPage() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const id = Number(useParams().id)
  const q = useQuery(authorQuery(id))
  const data: AuthorPageData | undefined = q.data
  const toggleRead = useQuickRead()
  const entry = useCallback((it: LibraryItem) => libraryEntry(it, t, (sid) => navigate(`/series/${sid}`), true, toggleRead), [t, navigate, toggleRead])

  const sections = useMemo<ShelfSection<LibraryItem>[]>(() => {
    if (!data) return []
    const several = data.libraries.length > 1
    return data.libraries.map((lib) => {
      const items = data.items.filter((it) => (it.type === 'series' ? it.series.library_id : it.book.library_id) === lib.id)
      return {
        key: lib.id,
        items,
        label: lib.name,
        head: several ? (
          <h2 className="au-section">
            <Link to={`/library/${lib.id}`}>{lib.name}</Link>
            <span className="meta">{t('library.volumes', { count: items.reduce((n, it) => n + (it.type === 'series' ? it.series.book_count : 1), 0) })}</span>
          </h2>
        ) : undefined,
      }
    })
  }, [data, t])

  const totals = useMemo(() => {
    let series = 0
    let books = 0
    for (const it of data?.items ?? []) {
      if (it.type === 'series') {
        series++
        books += it.series.book_count
      } else books++
    }
    return { series, books }
  }, [data])

  const missing = q.error instanceof ApiError && q.error.status === 404
  return (
    <div className="page-wide au-page">
      <div className="page-head">
        <BackButton to="/library" label={t('authors.back')} history />
        <div className="page-head-text">
          <span className="page-meta">{t('authors.title')}</span>
        </div>
      </div>
      {q.isError && (missing ? <LoadError kind="notFound" message={t('authors.notFound')} /> : <LoadError onRetry={() => void q.refetch()} />)}
      {data && (
        <>
          <Hero author={data.author} items={data.items} total={totals} />
          <VirtualShelves sections={sections} size={itemSize} fit={fitItem} keyOf={itemKey} entry={entry} restoreKey={`/author/${id}`} />
        </>
      )}
    </div>
  )
}
