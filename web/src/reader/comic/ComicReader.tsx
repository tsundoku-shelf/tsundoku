import { useQuery } from '@tanstack/react-query'
import { useReducedMotion } from 'motion/react'
import { useCallback, useEffect, useMemo, useRef, useState, type CSSProperties } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '../../api/client'
import { Chrome } from '../Chrome'
import { toggleFullscreen, useFullBleed } from '../fullscreen'
import { IconArrow, IconBookmark, IconList } from '../icons'
import { MarkButtons } from '../marks/MarkParts'
import { MarksLayer } from '../marks/MarksLayer'
import { MarksContent, SideDrawer, type MarksView } from '../marks/MarksPanel'
import { RemoveCover } from '../RemoveCover'
import { marksBetween, marksByPage, pageOf, pageStart } from '../marks/match'
import type { Box } from '../marks/place'
import { useNotes } from '../marks/useNotes'
import { Sheet } from '../phone/Sheet'
import { ZoomLayer } from '../phone/ZoomLayer'
import type { ComicSettings } from '../settings'
import { readerType } from '../settings'
import { PageTurner, type TurnerHandle } from '../turn/PageTurner'
import type { EngineProps, PageInfo } from '../types'
import { ThumbStrip } from '../ThumbStrip'
import { useSize } from '../useSize'
import { ComicPage } from './ComicPage'
import { ComicSettingsPanel } from './ComicSettingsPanel'
import { ComicSpread, PageMark } from './ComicSpread'
import { buildSpreads, isArt, pageDimensions, pageRatio, phoneDimensions, spreadIndexOf } from './layout'
import { PagesGrid, PagesHeader, PhoneBar, ViewHeader, ViewSettings } from './PhoneUI'
import { pageUrl, preload, setPageVersion, thumbUrl } from './preload'
import { Webtoon } from './Webtoon'

/** Manga and comic viewer: loads the page list, then hands over to the viewer. */
export default function ComicReader(props: EngineProps<ComicSettings>) {
  const { t } = useTranslation()
  const { book, onExit } = props
  const q = useQuery({
    queryKey: ['reader', 'pages', book.id],
    queryFn: async () => {
      const list = await api<{ pages: PageInfo[]; version?: string }>('GET', `/books/${book.id}/pages`)
      setPageVersion(book.id, list.version)
      return list
    },
    staleTime: Infinity,
    gcTime: 5 * 60_000,
    networkMode: 'always',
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

function Viewer({ book, settings, initialLocator, onPosition, onExit, marks, holdPosition, onFileChanged, pages }: EngineProps<ComicSettings> & { pages: PageInfo[] }) {
  const { t, i18n } = useTranslation()
  const reduce = useReducedMotion() ?? false
  const root = useRef<HTMLDivElement>(null)
  const box = useRef<HTMLDivElement>(null)
  const turner = useRef<TurnerHandle>(null)
  const { w, h } = useSize(box)
  // The whole screen: the stage shrinks while the view sheet is open, the layout must not change with it.
  const screen = useSize(root)
  const total = pages.length
  const s = settings.values
  const type = readerType(book.library_kind)

  const [page, setPage] = useState(() => Math.min(total, Math.max(1, Number.parseInt(initialLocator ?? '', 10) || 1)))
  const [chrome, setChrome] = useState(false)
  const [panel, setPanel] = useState(false)
  const [drawer, setDrawer] = useState(false)
  const [jump, setJump] = useState<{ page: number; nonce: number } | null>(null)
  // Phone: which bottom sheet is open, the scrubbed page, which half of a split artwork, zoomed in.
  const [sheet, setSheet] = useState<'none' | 'pages' | 'view' | 'marks'>('none')
  const [viewFull, setViewFull] = useState(false)
  const [scrub, setScrub] = useState<number | null>(null)
  const [sub, setSub] = useState(0)
  const [zoomed, setZoomed] = useState(false)
  const keepChrome = useRef(false)
  const tapTimer = useRef<ReturnType<typeof setTimeout>>(undefined)

  const vertical = s.direction === 'vertical'
  const rtl = s.direction === 'rtl'
  // A phone held upright: one page per screen, fitted to the width. This is the only place that decides it.
  const narrow = screen.w > 0 && screen.w < 700 && screen.h >= screen.w
  const double = !vertical && !narrow && (s.pages === 'double' || (s.pages === 'auto' && w > h && w >= 900))
  const split = narrow && !vertical && s.twoPage === 'separate'
  const spreads = useMemo(() => buildSpreads(pages, double, s.coverAlone, split ? { rtl } : undefined, rtl), [pages, double, s.coverAlone, split, rtl])
  const index = spreadIndexOf(spreads, page, split ? sub : 0)
  const ratio = useMemo(() => pageRatio(pages), [pages])
  const dim = narrow ? phoneDimensions(w, h, ratio) : pageDimensions(w, h, ratio, double ? 2 : 1, s.fit, s.pageNumbers)
  // Spreads (whole double-page artworks) always slide.
  const nearArt = narrow && [index - 1, index, index + 1].some((i) => spreads[i] && isArt(spreads[i]))
  const mode = nearArt ? 'slide' : s.pageTurn
  // Fullscreen on a phone: how far the cutout reaches into the page.
  const safe = useFullBleed()
  const cut = safe ? Math.max(0, safe.top - (dim.top ?? (h - dim.pageH) / 2)) : 0

  const here = vertical ? { first: page, last: page } : spreads[index]
  const pct = Math.round((here.last / total) * 100)
  const pageLabel =
    here.first === here.last
      ? t('reader.page.one', { n: here.first, total })
      : t('reader.page.two', { a: here.first, b: here.last, total })

  // ---- bookmarks and notes ----
  const notes = useNotes(marks)
  const { open: openTarget } = notes
  const noting = notes.target !== null
  const pageMarks = useMemo(() => marksByPage(marks.bookmarks, marks.notes), [marks.bookmarks, marks.notes])
  const openNotes = useCallback((ids: string[], anchor?: Box) => openTarget({ type: 'open', ids, anchor }), [openTarget])
  const bookmarksHere = marksBetween(marks.bookmarks, here.first, here.last)
  const spot = { locator: String(here.first), percent: pageStart(here.first, total), label: '' }
  const toggleBookmark = () => notes.toggleBookmark(bookmarksHere, spot)
  const newNote = () => {
    setPanel(false)
    setDrawer(false)
    // On a phone the sheet covers the lower half: the bars would leave nothing of the page.
    if (narrow) setChrome(false)
    openTarget({ type: 'new', spot })
  }
  const actions = useRef({ toggleBookmark, newNote })
  useEffect(() => {
    actions.current = { toggleBookmark, newNote }
  })

  const report = useCallback(
    (first: number, last: number) => onPosition(String(first), last / total),
    [onPosition, total],
  )
  const setIndex = useCallback(
    (i: number) => {
      const sp = spreads[i]
      if (!sp) return
      setSub(i - spreadIndexOf(spreads, sp.first))
      setPage(sp.first)
      report(sp.first, sp.last)
      // A page turn on the phone hides the bars (but not the jump of the progress track).
      if (narrow && !keepChrome.current) setChrome(false)
    },
    [spreads, report, narrow],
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
  // Phone: a single tap in the middle waits for a possible second tap (zoom) before it counts.
  const cancelTap = useCallback(() => clearTimeout(tapTimer.current), [])
  const delayedToggle = useCallback(() => {
    clearTimeout(tapTimer.current)
    tapTimer.current = setTimeout(toggleChrome, 260)
  }, [toggleChrome])
  useEffect(() => cancelTap, [cancelTap])

  const closeSheet = useCallback(() => {
    setSheet('none')
    setViewFull(false)
  }, [])
  const goToPage = (n: number) => {
    if (vertical) setJump({ page: n, nonce: (jump?.nonce ?? 0) + 1 })
    else turner.current?.goTo(spreadIndexOf(spreads, n))
  }
  const commitScrub = () => {
    if (scrub === null) return
    const n = scrub
    setScrub(null)
    keepChrome.current = true
    goToPage(n)
    keepChrome.current = false
  }
  const openSheet = (which: 'pages' | 'view' | 'marks') => {
    setSheet(which)
    setViewFull(false)
    setChrome(false)
  }

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (noting || e.defaultPrevented || e.ctrlKey || e.metaKey || e.altKey) return
      if (e.key === 'Escape') {
        if (sheet !== 'none') closeSheet()
        else if (panel) setPanel(false)
        else if (drawer) setDrawer(false)
        else if (chrome) setChrome(false)
        else return
        e.preventDefault()
        return
      }
      const el = e.target as HTMLElement
      if (el.closest('input, textarea, select, [role="dialog"], button')) return
      if (e.key === 'm' || e.key === 'M') return toggleChrome()
      if (e.key === 'f' || e.key === 'F') {
        if (!e.repeat) toggleFullscreen()
        return
      }
      if (/^[bn]$/i.test(e.key)) {
        e.preventDefault()
        if (e.key.toLowerCase() === 'n') actions.current.newNote()
        else if (!e.repeat) actions.current.toggleBookmark()
        return
      }
      if (vertical || zoomed) return // the column scrolls natively; a zoomed page does not turn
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
  }, [panel, drawer, noting, chrome, rtl, vertical, zoomed, sheet, closeSheet, spreads.length, toggleChrome])

  const bg = s.background
  const title = book.series_title && book.number != null ? t('reader.volumeTitle', { series: book.series_title, number: book.number }) : book.title
  const num = new Intl.NumberFormat(i18n.language, { style: 'percent' })
  const dirLabel = t(`reader.direction.${s.direction}`)
  const phonePage = here.first === here.last ? t('reader.cp.pageOne', { n: here.first, total }) : t('reader.cp.pageTwo', { a: here.first, b: here.last, total })
  const view: MarksView = {
    marks,
    pageText: (m) => t('reader.cp.pageN', { n: pageOf(m) }),
    thumb: (m) => <img src={thumbUrl(book.id, pageOf(m))} alt="" loading="lazy" decoding="async" draggable={false} />,
    onJump: (m) => {
      closeSheet()
      setDrawer(false)
      setChrome(false)
      goToPage(Math.min(total, Math.max(1, pageOf(m))))
    },
    onOpenNote: (m) => openTarget({ type: 'open', ids: [m.id] }),
  }
  const viewSnap = sheet !== 'view' ? 'closed' : viewFull ? 'full' : 'half'

  const turnerEl = w > 0 && (
            <PageTurner
              ref={turner}
              className={narrow ? 'turn-phone' : undefined}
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
              renderSpread={(i) => <ComicSpread bookId={book.id} spread={spreads[i]} rtl={rtl} gutter={s.gutter} done={(spreads[i].first - 1) / total} phone={narrow} numbers={s.pageNumbers} marks={pageMarks} onNotes={openNotes} />}
              renderFace={(i, side) => {
                const sp = spreads[i]
                // The marks of a page turn with it; `corner` is where they are on the resting spread.
                const face = (page: PageInfo, half?: 'left' | 'right', corner: 'left' | 'right' | null = 'right') => (
                  <>
                    <ComicPage bookId={book.id} page={page} half={half} numbers={s.pageNumbers} />
                    {corner && <PageMark n={page.n} side={corner} marks={pageMarks} />}
                  </>
                )
                if (sp.half) return face(sp.pages[0], sp.half)
                if (sp.wide) return face(sp.pages[0], side, side === 'right' ? 'right' : null)
                if (sp.blank) return side === sp.blank ? <span className="curl-void" /> : face(sp.pages[0], undefined, side)
                if (sp.pages.length === 2) {
                  const screen = rtl ? [sp.pages[1], sp.pages[0]] : sp.pages
                  return face(screen[side === 'left' ? 0 : 1], undefined, side)
                }
                return face(sp.pages[0])
              }}
              gutter={s.gutter}
              onMiddleTap={narrow ? delayedToggle : toggleChrome}
              blocked={panel || drawer || noting || sheet !== 'none'}
              onBlockedTap={() => {
                setPanel(false)
                setDrawer(false)
                closeSheet()
              }}
              labels={{ prev: t('reader.prevPage'), next: t('reader.nextPage') }}
            />
  )

  return (
    <div ref={root} className="reader" data-dark={bg !== 'paper'} data-bg={bg} data-dir={s.direction} data-tuck={chrome && !narrow} data-full={safe ? true : undefined} style={safe ? ({ '--rd-cut': `${cut}px` } as CSSProperties) : undefined}>
      <div ref={box} className="rd-stage">
        {vertical ? (
          <Webtoon bookId={book.id} pages={pages} initialPage={page} onPage={onScrollPage} onTap={sheet !== 'none' ? closeSheet : toggleChrome} jump={jump} marks={pageMarks} onNotes={openNotes} />
        ) : narrow ? (
          <ZoomLayer
            enabled={sheet === 'none' && !noting}
            boxW={dim.pageW}
            boxH={dim.pageH}
            resetKey={index}
            reduced={reduce}
            onTap={delayedToggle}
            onCancelTap={cancelTap}
            onZoomed={setZoomed}
          >
            {turnerEl}
          </ZoomLayer>
        ) : (
          turnerEl
        )}
      </div>

      {narrow && (
        <>
          {sheet !== 'none' && <button type="button" className="ph-scrim" data-full={sheet === 'pages' || sheet === 'marks' || viewFull} aria-label={t('reader.cp.close')} onClick={closeSheet} />}
          <Sheet snap={sheet === 'pages' ? 'full' : 'closed'} onSnap={(sn) => sn === 'closed' && closeSheet()} snaps={['closed', 'full']} viewH={screen.h} label={t('reader.cp.pages')} top={<PagesHeader info={book.number != null ? t('reader.cp.volumeShort', { n: book.number }) : ''} total={total} />} bare>
            <PagesGrid
              bookId={book.id}
              pages={pages}
              current={here.first}
              rtl={rtl}
              open={sheet === 'pages'}
              onPick={(n) => {
                closeSheet()
                setChrome(false)
                goToPage(n)
              }}
            />
          </Sheet>
          <Sheet snap={sheet === 'marks' ? 'full' : 'closed'} onSnap={(sn) => sn === 'closed' && closeSheet()} snaps={['closed', 'full']} viewH={screen.h} label={t('reader.marks.title')} top={null} bare>
            <MarksContent view={view} onClose={closeSheet} />
          </Sheet>
          <Sheet
            snap={viewSnap}
            onSnap={(sn) => {
              if (sn === 'closed') closeSheet()
              else setViewFull(sn === 'full')
            }}
            snaps={['closed', 'half', 'full']}
            viewH={screen.h}
            label={t('reader.cp.view')}
            top={<ViewHeader api={settings} manga={type === 'manga'} />}
          >
            <ViewSettings api={settings} />
          </Sheet>
        </>
      )}

      <RemoveCover
        book={book}
        offered={['cbz', 'cbr', 'cb7'].includes(book.format) && total >= 3 && here.first <= 2 && here.last >= 2}
        visible={chrome && !panel && !drawer && !noting && sheet === 'none'}
        keep={thumbUrl(book.id, 1)}
        drop={thumbUrl(book.id, 2)}
        body={() => ({ page: 2, pages: total })}
        locator={() => String(here.first)}
        holdPosition={holdPosition}
        onFileChanged={onFileChanged}
      />
      <SideDrawer open={drawer && !narrow} onClose={() => setDrawer(false)} label={t('reader.marks.title')}>
        <MarksContent view={view} onClose={() => setDrawer(false)} />
      </SideDrawer>
      <MarksLayer marks={marks} notes={notes} pageText={view.pageText} />

      <Chrome
        visible={chrome || (narrow && sheet !== 'none')}
        title={title}
        subtitle={narrow ? undefined : pageLabel}
        hideSettings={narrow}
        leading={
          narrow ? undefined : (
            <button type="button" className="btn icon rd-ib" aria-label={t('reader.marks.title')} title={t('reader.marks.title')} aria-haspopup="dialog" aria-expanded={drawer} data-on={drawer} onClick={() => { setDrawer((d) => !d); setPanel(false) }}>
              <IconList />
            </button>
          )
        }
        actions={<MarkButtons active={bookmarksHere.length > 0} onBookmark={toggleBookmark} onNote={newNote} noteOpen={noting} />}
        backText={t('reader.back')}
        backLabel={t('reader.backLabel')}
        onBack={onExit}
        settingsLabel={t('reader.settings.title')}
        settingsOpen={panel && !narrow}
        onNightOpen={() => {
          setPanel(false)
          setDrawer(false)
        }}
        onSettings={() => {
          setPanel((p) => !p)
          setDrawer(false)
        }}
        toggleLabel={t('reader.toggleMenu')}
        closeLabel={t('reader.book.close')}
        onToggle={toggleChrome}
        panel={narrow ? null : <ComicSettingsPanel api={settings} type={type} />}
        bottom={
          narrow ? (
            <PhoneBar
              bookId={book.id}
              total={total}
              page={here.first}
              scrub={scrub}
              dir={s.direction}
              pageLabel={phonePage}
              onScrub={setScrub}
              onCommit={commitScrub}
              onPages={() => openSheet('pages')}
              onView={() => openSheet('view')}
              pagesOpen={sheet === 'pages'}
              viewOpen={sheet === 'view'}
              extra={
                <button type="button" className="ph-btn" aria-haspopup="dialog" aria-expanded={sheet === 'marks'} onClick={() => openSheet('marks')}>
                  <IconBookmark />
                  <span>{t('reader.book.toc.bookmarks')}</span>
                </button>
              }
            />
          ) : (
          <>
            <span className="rd-dir">
              <IconArrow style={{ transform: s.direction === 'rtl' ? undefined : s.direction === 'ltr' ? 'rotate(180deg)' : 'rotate(-90deg)' }} />
              {dirLabel}
            </span>
            <div className="rd-mid">
              {!vertical && (
                <ThumbStrip
                  spreads={spreads}
                  index={index}
                  label={t('reader.thumbnails')}
                  goToLabel={(n) => t('reader.goToPage', { n })}
                  onGo={(i) => turner.current?.goTo(i)}
                  renderThumb={(n) => <img src={thumbUrl(book.id, n)} alt="" loading="lazy" decoding="async" draggable={false} />}
                />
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
          )
        }
      />
    </div>
  )
}
