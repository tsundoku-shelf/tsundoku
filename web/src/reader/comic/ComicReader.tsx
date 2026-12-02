import { useQuery } from '@tanstack/react-query'
import { useReducedMotion } from 'motion/react'
import { useCallback, useEffect, useMemo, useRef, useState, type CSSProperties } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '../../api'
import { Chrome } from '../Chrome'
import { IconArrow } from '../icons'
import type { ComicSettings } from '../settings'
import { readerType } from '../settings'
import { PageTurner, type TurnerHandle } from '../turn/PageTurner'
import type { EngineProps, PageInfo } from '../types'
import { useSize } from '../useSize'
import { ComicPage } from './ComicPage'
import { ComicSettingsPanel } from './ComicSettingsPanel'
import { ComicSpread } from './ComicSpread'
import { buildSpreads, pageDimensions, pageRatio, spreadIndexOf } from './layout'
import { pageUrl, preload } from './preload'
import { Webtoon } from './Webtoon'

/** Manga and comic viewer: loads the page list, then hands over to the viewer. */
export default function ComicReader(props: EngineProps<ComicSettings>) {
  const { t } = useTranslation()
  const { book, onExit } = props
  const q = useQuery({
    queryKey: ['reader', 'pages', book.id],
    queryFn: () => api<{ pages: PageInfo[] }>('GET', `/books/${book.id}/pages`),
    staleTime: Infinity,
    gcTime: 5 * 60_000,
  })
  if (q.isPending) {
    return (
      <div className="reader" data-dark="false" aria-busy="true">
        <div className="rd-status">{t('reader.loading')}</div>
      </div>
    )
  }
  if (q.isError || q.data.pages.length === 0) {
    return (
      <div className="reader" data-dark="false">
        <div className="rd-status">
          <p>{t(q.isError ? 'reader.pagesError' : 'reader.noPages')}</p>
          <div className="rd-status-actions">
            {q.isError && <button onClick={() => q.refetch()}>{t('actions.retry')}</button>}
            <button onClick={onExit}>{t('reader.back')}</button>
          </div>
        </div>
      </div>
    )
  }
  return <Viewer {...props} pages={q.data.pages} />
}

function Viewer({ book, settings, initialLocator, onPosition, onExit, pages }: EngineProps<ComicSettings> & { pages: PageInfo[] }) {
  const { t, i18n } = useTranslation()
  const reduce = useReducedMotion() ?? false
  const box = useRef<HTMLDivElement>(null)
  const turner = useRef<TurnerHandle>(null)
  const { w, h } = useSize(box)
  const total = pages.length
  const s = settings.values
  const type = readerType(book.library_kind)

  const [page, setPage] = useState(() => Math.min(total, Math.max(1, Number.parseInt(initialLocator ?? '', 10) || 1)))
  const [chrome, setChrome] = useState(false)
  const [panel, setPanel] = useState(false)
  const [jump, setJump] = useState<{ page: number; nonce: number } | null>(null)

  const vertical = s.direction === 'vertical'
  const rtl = s.direction === 'rtl'
  // A phone held upright: one page, sliding; curl and spreads need room.
  const narrow = w > 0 && w < 700 && h >= w
  const double = !vertical && !narrow && (s.pages === 'double' || (s.pages === 'auto' && w > h && w >= 900))
  const spreads = useMemo(() => buildSpreads(pages, double, s.coverAlone), [pages, double, s.coverAlone])
  const index = spreadIndexOf(spreads, page)
  const ratio = useMemo(() => pageRatio(pages), [pages])
  const dim = pageDimensions(w, h, ratio, double ? 2 : 1, s.fit)
  const mode = narrow && s.pageTurn !== 'off' ? 'slide' : s.pageTurn

  const here = vertical ? { first: page, last: page } : spreads[index]
  const pct = Math.round((here.last / total) * 100)
  const pageLabel =
    here.first === here.last
      ? t('reader.page.one', { n: here.first, total })
      : t('reader.page.two', { a: here.first, b: here.last, total })

  const report = useCallback(
    (first: number, last: number) => onPosition(String(first), last / total),
    [onPosition, total],
  )
  const setIndex = useCallback(
    (i: number) => {
      const sp = spreads[i]
      if (!sp) return
      setPage(sp.first)
      report(sp.first, sp.last)
    },
    [spreads, report],
  )
  const onScrollPage = useCallback(
    (n: number) => {
      setPage(n)
      report(n, n)
    },
    [report],
  )

  // Decode the neighbours ahead of time; the two next to the current spread are in the DOM already.
  useEffect(() => {
    if (vertical) return
    for (const k of [1, -1, 2, 3, -2]) spreads[index + k]?.pages.forEach((p) => preload(pageUrl(book.id, p.n)))
  }, [vertical, spreads, index, book.id])

  const toggleChrome = useCallback(() => {
    setChrome((c) => !c)
    setPanel(false)
  }, [])

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.defaultPrevented || e.ctrlKey || e.metaKey || e.altKey) return
      if (e.key === 'Escape') {
        if (panel) setPanel(false)
        else if (chrome) setChrome(false)
        else return
        e.preventDefault()
        return
      }
      const el = e.target as HTMLElement
      if (el.closest('input, textarea, select, [role="dialog"], button')) return
      if (e.key === 'm' || e.key === 'M') return toggleChrome()
      if (vertical) return // the column scrolls natively
      const next = () => turner.current?.turn(1)
      const prev = () => turner.current?.turn(-1)
      const to = (i: number) => turner.current?.goTo(i)
      switch (e.key) {
        case 'ArrowRight':
          if (rtl) prev()
          else next()
          break
        case 'ArrowLeft':
          if (rtl) next()
          else prev()
          break
        case 'ArrowDown':
        case 'PageDown':
          next()
          break
        case ' ':
          if (e.shiftKey) prev()
          else next()
          break
        case 'ArrowUp':
        case 'PageUp':
          prev()
          break
        case 'Home':
          to(0)
          break
        case 'End':
          to(spreads.length - 1)
          break
        default:
          return
      }
      e.preventDefault()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [panel, chrome, rtl, vertical, spreads.length, toggleChrome])

  const bg = s.background
  const title = book.series_title && book.number != null ? t('reader.volumeTitle', { series: book.series_title, number: book.number }) : book.title
  const num = new Intl.NumberFormat(i18n.language, { style: 'percent' })
  const dirLabel = t(`reader.direction.${s.direction}`)

  return (
    <div className="reader" data-dark={bg !== 'paper'} data-bg={bg} data-dir={s.direction}>
      <div ref={box} className="rd-stage">
        {vertical ? (
          <Webtoon bookId={book.id} pages={pages} initialPage={page} onPage={onScrollPage} onTap={toggleChrome} jump={jump} />
        ) : (
          w > 0 && (
            <PageTurner
              ref={turner}
              count={spreads.length}
              index={index}
              onIndexChange={setIndex}
              rtl={rtl}
              mode={mode}
              reducedMotion={reduce}
              slots={(i) => spreads[i].slots}
              pageW={dim.pageW}
              pageH={dim.pageH}
              contentH={dim.contentH}
              top={dim.top}
              renderSpread={(i) => <ComicSpread bookId={book.id} spread={spreads[i]} rtl={rtl} gutter={s.gutter} done={(spreads[i].first - 1) / total} />}
              renderFace={(i, side) => {
                const sp = spreads[i]
                if (sp.wide) return <ComicPage bookId={book.id} page={sp.pages[0]} half={side} />
                if (sp.pages.length === 2) {
                  const screen = rtl ? [sp.pages[1], sp.pages[0]] : sp.pages
                  return <ComicPage bookId={book.id} page={screen[side === 'left' ? 0 : 1]} />
                }
                return <ComicPage bookId={book.id} page={sp.pages[0]} />
              }}
              gutter={s.gutter}
              onMiddleTap={toggleChrome}
              blocked={panel}
              onBlockedTap={() => setPanel(false)}
              labels={{ prev: t('reader.prevPage'), next: t('reader.nextPage') }}
            />
          )
        )}
      </div>

      <Chrome
        visible={chrome}
        title={title}
        subtitle={pageLabel}
        backText={t('reader.back')}
        backLabel={t('reader.backLabel')}
        onBack={onExit}
        settingsLabel={t('reader.settings.title')}
        settingsOpen={panel}
        onSettings={() => setPanel((p) => !p)}
        toggleLabel={t('reader.toggleMenu')}
        onToggle={toggleChrome}
        panel={<ComicSettingsPanel api={settings} type={type} />}
        bottom={
          <>
            <span className="rd-dir">
              <IconArrow style={{ transform: s.direction === 'rtl' ? undefined : s.direction === 'ltr' ? 'rotate(180deg)' : 'rotate(-90deg)' }} />
              {dirLabel}
            </span>
            <div className="rd-mid">
              {!vertical && (
                <ul className="rd-thumbs" aria-label={t('reader.thumbnails')}>
                  {spreads.slice(Math.max(0, index - 5), index + 6).map((sp, k) => {
                    const i = Math.max(0, index - 5) + k
                    const near = Math.abs(i - index) <= 3
                    return (
                      <li key={sp.first}>
                        <button
                          type="button"
                          aria-label={t('reader.goToPage', { n: sp.first })}
                          aria-current={i === index ? 'page' : undefined}
                          onClick={() => turner.current?.goTo(i)}
                        >
                          {sp.pages.map((p) => (
                            <span key={p.n} className="rd-thumb">
                              {near && <img src={pageUrl(book.id, p.n)} alt="" loading="lazy" decoding="async" draggable={false} />}
                            </span>
                          ))}
                        </button>
                      </li>
                    )
                  })}
                </ul>
              )}
              <input
                type="range"
                className="rd-range"
                dir={rtl ? 'rtl' : 'ltr'}
                aria-label={t('reader.position')}
                aria-valuetext={pageLabel}
                min={vertical ? 1 : 0}
                max={vertical ? total : Math.max(0, spreads.length - 1)}
                value={vertical ? page : index}
                style={{ '--fill': `${(vertical ? (page - 1) / Math.max(1, total - 1) : index / Math.max(1, spreads.length - 1)) * 100}%` } as CSSProperties}
                onChange={(e) => {
                  const v = Number(e.target.value)
                  if (vertical) setJump({ page: v, nonce: (jump?.nonce ?? 0) + 1 })
                  else turner.current?.goTo(v)
                }}
              />
            </div>
            <span className="rd-pct">{num.format(pct / 100)}</span>
          </>
        }
      />
    </div>
  )
}
