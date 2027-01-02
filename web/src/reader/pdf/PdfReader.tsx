// Engine for PDF files on top of PDF.js, loaded lazily (the library and its worker are chunks of
// their own). Pages are drawn like the pages of a comic: same page turner, chrome and phone layout,
// only the page content is a canvas with a text layer and links on top. See docs/reader.md ("PDF").
import { useReducedMotion } from 'motion/react'
import { useCallback, useEffect, useMemo, useRef, useState, type CSSProperties } from 'react'
import { useTranslation } from 'react-i18next'
import { TocContent, TocDrawer, SearchPanel } from '../book/Panels'
import '../book/book.css'
import { ComicSettingsPanel } from '../comic/ComicSettingsPanel'
import { ComicSpread, PageMark } from '../comic/ComicSpread'
import { buildSpreads, pageDimensions, phoneDimensions, spreadIndexOf, isArt } from '../comic/layout'
import { PagesGrid, PagesHeader, PhoneBar, ViewHeader, ViewSettings } from '../comic/PhoneUI'
import { Chrome } from '../Chrome'
import { toggleFullscreen, useFullBleed } from '../fullscreen'
import { IconArrow, IconList, IconSearch, IconText } from '../icons'
import { MarkButtons } from '../marks/MarkParts'
import { MarksLayer } from '../marks/MarksLayer'
import type { MarksView } from '../marks/MarksPanel'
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
import { PdfContext, type PdfCtx } from './context'
import { PdfDoc } from './document'
import { currentEntry, loadOutline, pageOfEntry, withPage, type Outline } from './outline'
import { isPasswordError, loadPdfjs, openPdf, type PdfLib } from './pdfjs'
import { useLongPressSelect } from './longpress'
import { PdfPage, PdfThumb } from './PdfPage'
import { PageRenderer } from './render'
import { searchDoc } from './search'
import type { FlatToc } from '../book/controller'
import './pdf.css'

type Load = { state: 'loading' } | { state: 'error'; password: boolean } | { state: 'ready'; lib: PdfLib; doc: PdfDoc; renderer: PageRenderer }

export default function PdfReader(props: EngineProps<ComicSettings>) {
  const { t } = useTranslation()
  const { book, onExit } = props
  const [load, setLoad] = useState<Load>({ state: 'loading' })
  const [attempt, setAttempt] = useState(0)
  const locator = useRef(props.initialLocator)

  useEffect(() => {
    let dead = false
    let made: { doc: PdfDoc; renderer: PageRenderer } | null = null
    void (async () => {
      try {
        const lib = await loadPdfjs()
        // Reading ahead (all page sizes, the whole outline) only for files that are cheap to read completely.
        const doc = new PdfDoc(await openPdf(book.id), (book.size_bytes ?? Infinity) <= 48 * 1024 * 1024)
        const start = Math.min(doc.total, Math.max(1, Number.parseInt(locator.current ?? '', 10) || 1))
        // Sizes around the first page are known before anything is laid out.
        await Promise.all([doc.measure(1), doc.measureRange(start - 3, start + 4)])
        if (dead) return doc.destroy()
        made = { doc, renderer: new PageRenderer(doc) }
        setLoad({ state: 'ready', lib, ...made })
      } catch (e) {
        console.warn('pdf failed to open', e)
        if (!dead) setLoad({ state: 'error', password: isPasswordError(e) })
      }
    })()
    return () => {
      dead = true
      made?.renderer.destroy()
      made?.doc.destroy()
    }
  }, [book.id, book.size_bytes, attempt])

  if (load.state === 'ready') return <Viewer {...props} lib={load.lib} doc={load.doc} renderer={load.renderer} />
  if (load.state === 'loading') {
    return (
      <div className="reader" data-dark="false" aria-busy="true">
        <div className="rd-status">{t('reader.loading')}</div>
      </div>
    )
  }
  return (
    <div className="reader" data-dark="false">
      <div className="rd-status">
        <h1>{book.title}</h1>
        <p>{t(load.password ? 'reader.pdf.password' : 'reader.pdf.openError')}</p>
        <div className="rd-status-actions">
          {!load.password && (
            <button
              onClick={() => {
                setLoad({ state: 'loading' })
                setAttempt((n) => n + 1)
              }}
            >
              {t('actions.retry')}
            </button>
          )}
          <a className="button" href={`/api/v1/books/${book.id}/file`} download>
            {t('reader.download')}
          </a>
          <button onClick={onExit}>{t('reader.back')}</button>
        </div>
      </div>
    </div>
  )
}

/** Typical shape of a page: the median width / height of the document. */
function medianRatio(pages: PageInfo[]): number {
  const r = pages.filter((p) => p.width > 0 && p.height > 0).map((p) => p.width / p.height).sort((a, b) => a - b)
  return r.length ? Math.min(3, Math.max(0.3, r[Math.floor(r.length / 2)])) : 0.7
}

function Viewer({ book, settings, initialLocator, onPosition, onExit, marks, lib, doc, renderer }: EngineProps<ComicSettings> & { lib: PdfLib; doc: PdfDoc; renderer: PageRenderer }) {
  const { t, i18n } = useTranslation()
  const reduce = useReducedMotion() ?? false
  const root = useRef<HTMLDivElement>(null)
  const box = useRef<HTMLDivElement>(null)
  const turner = useRef<TurnerHandle>(null)
  const { w, h } = useSize(box)
  // The whole screen: the stage shrinks while a sheet is open, the layout must not change with it.
  const screen = useSize(root)
  const total = doc.total
  const s = settings.values
  const type = readerType(book.library_kind)

  const [page, setPage] = useState(() => Math.min(total, Math.max(1, Number.parseInt(initialLocator ?? '', 10) || 1)))
  const [chrome, setChrome] = useState(false)
  const [panel, setPanel] = useState(false)
  const [drawer, setDrawer] = useState(false)
  const [search, setSearch] = useState(false)
  const [sheet, setSheet] = useState<'none' | 'pages' | 'view' | 'toc'>('none')
  const [viewFull, setViewFull] = useState(false)
  const [scrub, setScrub] = useState<number | null>(null)
  const [zoomed, setZoomed] = useState(false)
  const [zoomQ, setZoomQ] = useState(1)
  const [select, setSelect] = useState(false)
  const [outline, setOutline] = useState<Outline>({ items: [], dests: new Map() })
  const [hitQuery, setHitQuery] = useState('')
  const [hitFocus, setHitFocus] = useState<number | null>(null)
  const [, setSizesVersion] = useState(0) // page sizes arrive while reading; doc.pages() changes with them
  const keepChrome = useRef(false)
  const tapTimer = useRef<ReturnType<typeof setTimeout>>(undefined)
  const zoomTimer = useRef<ReturnType<typeof setTimeout>>(undefined)
  const searchToken = useRef(0)
  // Selection mode entered by a long press (it ends with the selection); the button's mode stays until toggled.
  const pressed = useRef(false)
  const live = useRef({ blocked: false, zoomed: false, select: false })

  const rtl = s.direction === 'rtl' // vertical (webtoon) does not exist for PDFs
  // A phone held upright: one page per screen, fitted to the width. This is the only place that decides it.
  const narrow = screen.w > 0 && screen.w < 700 && screen.h >= screen.w

  // ---- pages ----
  const real = doc.pages()
  const ratio = useMemo(() => medianRatio(real), [real])
  // Landscape pages are spreads (like wide comic pages) unless the document is landscape throughout.
  const layout = useMemo<PageInfo[]>(
    () =>
      real.map((p) => {
        const r = p.width / p.height
        return { n: p.n, width: r > 1 && r > ratio * 1.25 ? 2 : 1, height: 1 }
      }),
    [real, ratio],
  )
  const double = !narrow && (s.pages === 'double' || (s.pages === 'auto' && ratio <= 1 && w > h && w >= 900))
  const spreads = useMemo(() => buildSpreads(layout, double, s.coverAlone, undefined, rtl), [layout, double, s.coverAlone, rtl])
  const index = spreadIndexOf(spreads, page)
  const dim = narrow ? phoneDimensions(w, h, ratio) : pageDimensions(w, h, ratio, double ? 2 : 1, s.fit, s.pageNumbers)
  // Fullscreen on a phone: how far the cutout reaches into the page.
  const safe = useFullBleed()
  const cut = safe ? Math.max(0, safe.top - (dim.top ?? (h - dim.pageH) / 2)) : 0
  // Spreads (whole double-page artworks) always slide.
  const nearArt = narrow && [index - 1, index, index + 1].some((i) => spreads[i] && isArt(spreads[i]))
  const mode = nearArt ? 'slide' : s.pageTurn

  useEffect(() => doc.scan(() => setSizesVersion((v) => v + 1)), [doc])
  useEffect(() => {
    let live = true
    void doc.nearby(page).then((changed) => live && changed && setSizesVersion((v) => v + 1))
    return () => {
      live = false
    }
  }, [doc, page])

  // ---- outline ----
  useEffect(() => {
    let live = true
    void loadOutline(doc).then((o) => live && setOutline(o))
    return () => {
      live = false
    }
  }, [doc])

  const here = spreads[index]
  const pct = Math.round((here.last / total) * 100)
  const pageLabel = here.first === here.last ? t('reader.page.one', { n: here.first, total }) : t('reader.page.two', { a: here.first, b: here.last, total })
  const toc = outline.items
  const chapter = currentEntry(toc, here.last) // a chapter that starts on the right page of a spread counts

  // ---- bookmarks and notes ----
  const notes = useNotes(marks)
  const { open: openTarget } = notes
  const noting = notes.target !== null
  const pageMarks = useMemo(() => marksByPage(marks.bookmarks, marks.notes), [marks.bookmarks, marks.notes])
  const openNotes = useCallback((ids: string[], anchor?: Box) => openTarget({ type: 'open', ids, anchor }), [openTarget])
  const bookmarksHere = marksBetween(marks.bookmarks, here.first, here.last)
  const spot = { locator: String(here.first), percent: pageStart(here.first, total), label: '' }
  const toggleBookmark = () => notes.toggleBookmark(bookmarksHere, spot)

  const report = useCallback((first: number, last: number) => onPosition(String(first), last / total), [onPosition, total])
  const setIndex = useCallback(
    (i: number) => {
      const sp = spreads[i]
      if (!sp) return
      setPage(sp.first)
      report(sp.first, sp.last)
      // A page turn on the phone hides the bars (but not the jump of the progress track).
      if (narrow && !keepChrome.current) setChrome(false)
    },
    [spreads, report, narrow],
  )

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
  useEffect(() => () => {
    clearTimeout(tapTimer.current)
    clearTimeout(zoomTimer.current)
  }, [])

  // After a zoom gesture has settled, the page under it is drawn again at the new scale.
  const onScale = useCallback((scale: number) => {
    clearTimeout(zoomTimer.current)
    zoomTimer.current = setTimeout(() => setZoomQ(scale <= 1.05 ? 1 : Math.min(4, Math.ceil(scale * 2) / 2)), 180)
  }, [])

  const closeSheet = useCallback(() => {
    setSheet('none')
    setViewFull(false)
  }, [])
  const closeAll = useCallback(() => {
    setPanel(false)
    setDrawer(false)
    setSearch(false)
  }, [])
  const newNote = () => {
    closeAll()
    if (select) setSelect(false)
    // On a phone the sheet covers the lower half: the bars would leave nothing of the page.
    if (narrow) setChrome(false)
    openTarget({ type: 'new', spot })
  }
  const actions = useRef({ toggleBookmark, newNote })
  useEffect(() => {
    actions.current = { toggleBookmark, newNote }
  })
  const goToPage = useCallback(
    (n: number) => {
      turner.current?.goTo(spreadIndexOf(spreads, n))
    },
    [spreads],
  )
  const commitScrub = () => {
    if (scrub === null) return
    const n = scrub
    setScrub(null)
    keepChrome.current = true
    goToPage(n)
    keepChrome.current = false
  }
  const openSheet = (which: 'pages' | 'view' | 'toc') => {
    setSheet(which)
    setViewFull(false)
    setChrome(false)
    setSearch(false)
  }

  useEffect(() => {
    live.current = { blocked: noting || panel || drawer || search || sheet !== 'none', zoomed, select }
    if (!select) pressed.current = false
  })
  useLongPressSelect({
    box,
    enabled: true,
    allowed: () => !live.current.blocked && !live.current.zoomed && !live.current.select,
    start: () => {
      cancelTap()
      pressed.current = true
      setSelect(true)
    },
    end: () => {
      pressed.current = false
      setSelect(false)
    },
    active: () => pressed.current,
  })

  const ctx = useMemo<PdfCtx>(() => ({ lib, doc, renderer, goto: goToPage }), [lib, doc, renderer, goToPage])

  const anyOpen = panel || drawer || search

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (noting || e.defaultPrevented || e.ctrlKey || e.metaKey || e.altKey) return
      if (e.key === 'Escape') {
        if (sheet !== 'none') closeSheet()
        else if (anyOpen) closeAll()
        else if (select) setSelect(false)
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
      if (zoomed) return // a zoomed page does not turn
      const next = () => turner.current?.turn(1)
      const prev = () => turner.current?.turn(-1)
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
          turner.current?.goTo(0)
          break
        case 'End':
          turner.current?.goTo(spreads.length - 1)
          break
        default:
          return
      }
      e.preventDefault()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [anyOpen, noting, sheet, select, chrome, rtl, zoomed, closeSheet, closeAll, spreads.length, toggleChrome])

  // ---- search ----
  const runSearch = useCallback(
    async (q: string, onGroup: Parameters<typeof searchDoc>[4], onProgress: (p: number) => void) => {
      const mine = ++searchToken.current
      setHitQuery(q)
      setHitFocus(null)
      await searchDoc(doc, q, (n) => t('reader.pdf.searchPage', { n }), () => searchToken.current === mine, onGroup, onProgress)
    },
    [doc, t],
  )
  const selectHit = (id: string) => {
    const [n, k] = id.split(':').map(Number)
    setSearch(false)
    setChrome(false)
    setHitFocus(k)
    goToPage(n)
  }
  const clearSearch = () => {
    searchToken.current++
    setHitQuery('')
    setHitFocus(null)
  }

  // ---- derived chrome ----
  const bg = s.background
  const num = new Intl.NumberFormat(i18n.language, { style: 'percent' })
  const phonePage = here.first === here.last ? t('reader.cp.pageOne', { n: here.first, total }) : t('reader.cp.pageTwo', { a: here.first, b: here.last, total })
  const viewSnap = sheet !== 'view' ? 'closed' : viewFull ? 'full' : 'half'
  const spreadMax = Math.max(1, spreads.length - 1)
  const ticks = useMemo(() => {
    const known = toc.filter((it) => it.index > 0)
    const top = known.filter((it) => it.depth === 0)
    const use = top.length >= 2 ? top : known.filter((it) => it.depth <= 1)
    return use.length > 80 ? top : use
  }, [toc])
  const wideTicks = useMemo(() => [...new Set(ticks.map((it) => Math.round((spreadIndexOf(spreads, it.index) / spreadMax) * 1000) / 1000))].filter((f) => f > 0 && f < 1), [ticks, spreads, spreadMax])
  const phoneTicks = useMemo(() => [...new Set(ticks.map((it) => Math.round(((it.index - 1) / Math.max(1, total - 1)) * 1000) / 1000))].filter((f) => f > 0 && f < 1), [ticks, total])
  const jumpToc = (it: FlatToc) => {
    setDrawer(false)
    closeSheet()
    setChrome(false)
    void pageOfEntry(doc, outline, it).then((n) => {
      if (n === null) return
      // The page is known now: the chapter shows in the title and on the track from here on.
      if (it.index === 0) setOutline((o) => ({ ...o, items: o.items.map((x) => (x.id === it.id ? withPage(doc, x, n) : x)) }))
      goToPage(n)
    })
  }

  const view: MarksView = {
    marks,
    pageText: (m) => t('reader.cp.pageN', { n: pageOf(m) }),
    thumb: (m) => <PdfThumb n={Math.min(total, Math.max(1, pageOf(m)))} />,
    onJump: (m) => {
      setDrawer(false)
      closeSheet()
      setChrome(false)
      goToPage(Math.min(total, Math.max(1, pageOf(m))))
    },
    onOpenNote: (m) => openTarget({ type: 'open', ids: [m.id] }),
  }

  const draw = (i: number) => (p: PageInfo, half?: 'left' | 'right') => {
    const r = real[p.n - 1]
    return <PdfPage page={p} w={r.width} h={r.height} half={half} current={i === index} zoom={zoomQ} query={hitQuery} focus={hitFocus} select={select} numbers={s.pageNumbers} />
  }
  const face = (i: number, side: 'left' | 'right') => {
    const sp = spreads[i]
    // The marks of a page turn with it; `corner` is where they are on the resting spread.
    const still = (p: PageInfo, half?: 'left' | 'right', corner: 'left' | 'right' | null = 'right') => (
      <>
        <PdfPage page={p} w={real[p.n - 1].width} h={real[p.n - 1].height} half={half} current={false} zoom={1} query="" focus={null} select={false} numbers={s.pageNumbers} />
        {corner && <PageMark n={p.n} side={corner} marks={pageMarks} />}
      </>
    )
    if (sp.wide) return still(sp.pages[0], side, side === 'right' ? 'right' : null)
    if (sp.blank) return side === sp.blank ? <span className="curl-void" /> : still(sp.pages[0], undefined, side)
    if (sp.pages.length === 2) {
      const ordered = rtl ? [sp.pages[1], sp.pages[0]] : sp.pages
      return still(ordered[side === 'left' ? 0 : 1], undefined, side)
    }
    return still(sp.pages[0])
  }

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
      renderSpread={(i) => <ComicSpread bookId={book.id} spread={spreads[i]} rtl={rtl} gutter={s.gutter} done={(spreads[i].first - 1) / total} phone={narrow} renderPage={draw(i)} marks={pageMarks} onNotes={openNotes} ratioOf={(n) => real[n - 1].width / real[n - 1].height} />}
      renderFace={face}
      gutter={s.gutter}
      inputOff={select}
      onMiddleTap={narrow ? delayedToggle : toggleChrome}
      blocked={anyOpen || noting || sheet !== 'none'}
      onBlockedTap={() => {
        closeAll()
        closeSheet()
      }}
      labels={{ prev: t('reader.prevPage'), next: t('reader.nextPage') }}
    />
  )

  const selectBtn = (
    <button
      type="button"
      className="btn icon rd-ib"
      aria-label={t('reader.pdf.select')}
      aria-pressed={select}
      data-on={select}
      title={t('reader.pdf.selectHint')}
      onClick={() => {
        pressed.current = false
        setSelect((v) => !v)
        closeAll()
        setChrome(true)
      }}
    >
      <IconText />
    </button>
  )

  return (
    <PdfContext value={ctx}>
      <div ref={root} className="reader pdf" data-dark={bg !== 'paper'} data-bg={bg} data-dir={s.direction} data-select={select} data-tuck={(chrome || select) && !narrow} data-full={safe ? true : undefined} style={safe ? ({ '--rd-cut': `${cut}px` } as CSSProperties) : undefined}>
        <div ref={box} className="rd-stage">
          {narrow ? (
            <ZoomLayer enabled={sheet === 'none' && !select && !noting} boxW={dim.pageW} boxH={dim.pageH} resetKey={index} reduced={reduce} onTap={delayedToggle} onCancelTap={cancelTap} onZoomed={setZoomed} onScale={onScale}>
              {turnerEl}
            </ZoomLayer>
          ) : (
            turnerEl
          )}
        </div>

        {narrow && (
          <>
            {sheet !== 'none' && <button type="button" className="ph-scrim" data-full={sheet !== 'view' || viewFull} aria-label={t('reader.cp.close')} onClick={closeSheet} />}
            <Sheet snap={sheet === 'toc' ? 'full' : 'closed'} onSnap={(sn) => sn === 'closed' && closeSheet()} snaps={['closed', 'full']} viewH={screen.h} label={t('reader.book.toc.title')} top={null} bare>
              <TocContent view={view} open={sheet === 'toc'} totalPages={total} items={toc} currentId={chapter?.id ?? null} onClose={closeSheet} onSelect={jumpToc} />
            </Sheet>
            <Sheet snap={sheet === 'pages' ? 'full' : 'closed'} onSnap={(sn) => sn === 'closed' && closeSheet()} snaps={['closed', 'full']} viewH={screen.h} label={t('reader.cp.pages')} top={<PagesHeader info="" total={total} />} bare>
              <PagesGrid
                bookId={book.id}
                pages={real}
                current={here.first}
                rtl={rtl}
                open={sheet === 'pages'}
                thumb={(n) => <PdfThumb n={n} />}
                onPick={(n) => {
                  closeSheet()
                  setChrome(false)
                  goToPage(n)
                }}
              />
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
              top={<ViewHeader api={settings} manga={type === 'manga'} typeLabel={t(`reader.scope.${type}`)} bookLabel={t('reader.scope.bookOnly')} />}
            >
              <ViewSettings api={settings} pdf />
            </Sheet>
          </>
        )}

        {!narrow && (
          <TocDrawer
            view={view}
            open={drawer}
            onClose={() => setDrawer(false)}
            items={toc}
            currentId={chapter?.id ?? null}
            onSelect={jumpToc}
          />
        )}
        <SearchPanel open={search && chrome} onClose={() => setSearch(false)} run={runSearch} onSelect={selectHit} onClear={clearSearch} />

        <MarksLayer marks={marks} notes={notes} pageText={view.pageText} />

        <Chrome
          visible={chrome || select || (narrow && sheet !== 'none')}
          title={book.title}
          subtitle={narrow ? undefined : chapter?.label ? `${chapter.label} · ${pageLabel}` : pageLabel}
          hideSettings={narrow}
          leading={
            narrow ? undefined : (
              <button type="button" className="btn icon rd-ib" aria-label={t('reader.book.toc.title')} aria-haspopup="dialog" aria-expanded={drawer} data-on={drawer} onClick={() => { setDrawer((d) => !d); setPanel(false); setSearch(false) }}>
                <IconList />
              </button>
            )
          }
          actions={
            <>
              {!narrow && (
                <button type="button" className="btn icon rd-ib" aria-label={t('reader.book.search.title')} aria-haspopup="dialog" aria-expanded={search} data-on={search} onClick={() => { setSearch((v) => !v); setPanel(false); setDrawer(false) }}>
                  <IconSearch />
                </button>
              )}
              {selectBtn}
              <MarkButtons active={bookmarksHere.length > 0} onBookmark={toggleBookmark} onNote={newNote} noteOpen={noting} />
            </>
          }
          backText={t('reader.back')}
          backLabel={t('reader.backLabel')}
          onBack={onExit}
          settingsLabel={t('reader.settings.title')}
          settingsOpen={panel && !narrow}
          onNightOpen={closeAll}
          onSettings={() => {
            setPanel((p) => !p)
            setSearch(false)
            setDrawer(false)
          }}
          toggleLabel={t('reader.toggleMenu')}
        closeLabel={t('reader.book.close')}
          onToggle={toggleChrome}
          panel={narrow ? null : <ComicSettingsPanel api={settings} type={type} pdf />}
          bottom={
            narrow ? (
              <PhoneBar
                bookId={book.id}
                total={total}
                page={here.first}
                scrub={scrub}
                dir={s.direction === 'rtl' ? 'rtl' : 'ltr'}
                pageLabel={phonePage}
                onScrub={setScrub}
                onCommit={commitScrub}
                onPages={() => openSheet('pages')}
                onView={() => openSheet('view')}
                pagesOpen={sheet === 'pages'}
                viewOpen={sheet === 'view'}
                thumb={(n) => <PdfThumb n={n} />}
                ticks={phoneTicks}
                extra={
                  <>
                    <button type="button" className="ph-btn" aria-haspopup="dialog" aria-expanded={sheet === 'toc'} onClick={() => openSheet('toc')}>
                      <IconList />
                      <span>{t('reader.book.toc.title')}</span>
                    </button>
                    <button type="button" className="ph-btn" aria-haspopup="dialog" aria-expanded={search} onClick={() => setSearch((v) => !v)}>
                      <IconSearch />
                      <span>{t('reader.book.search.short')}</span>
                    </button>
                  </>
                }
              />
            ) : (
              <>
                <span className="rd-dir">
                  <IconArrow style={{ transform: rtl ? undefined : 'rotate(180deg)' }} />
                  {t(`reader.direction.${rtl ? 'rtl' : 'ltr'}`)}
                </span>
                <div className="rd-mid">
                  <ThumbStrip
                    spreads={spreads}
                    index={index}
                    label={t('reader.thumbnails')}
                    goToLabel={(n) => t('reader.goToPage', { n })}
                    onGo={(i) => turner.current?.goTo(i)}
                    renderThumb={(n) => <PdfThumb n={n} />}
                  />
                  <div className="pdf-track">
                    <input
                      type="range"
                      className="rd-range"
                      dir={rtl ? 'rtl' : 'ltr'}
                      aria-label={t('reader.position')}
                      aria-valuetext={pageLabel}
                      min={0}
                      max={spreadMax}
                      value={index}
                      style={{ '--fill': `${(index / spreadMax) * 100}%` } as CSSProperties}
                      onChange={(e) => turner.current?.goTo(Number(e.target.value))}
                    />
                    {wideTicks.length > 0 && (
                      <div className="pdf-ticks" aria-hidden="true">
                        {wideTicks.map((f) => (
                          <i key={f} style={{ [rtl ? 'right' : 'left']: `${f * 100}%` }} />
                        ))}
                      </div>
                    )}
                  </div>
                </div>
                <span className="rd-pct">{num.format(pct / 100)}</span>
              </>
            )
          }
        />
      </div>
    </PdfContext>
  )
}
