// Engine for reflowable books (EPUB, MOBI, AZW3) on top of foliate-js. Loaded lazily; foliate-js and
// the fonts are only fetched when a book is opened / a font is chosen.
import type { TFunction } from 'i18next'
import { AnimatePresence, useReducedMotion } from 'motion/react'
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore, type CSSProperties, type WheelEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { atLeast, useAuth } from '../../auth'
import { Chrome } from '../Chrome'
import { NightButton } from '../night/NightPanel'
import { toggleFullscreen, useFullBleed } from '../fullscreen'
import { IconList, IconSearch, IconSliders, IconSpeak } from '../icons'
import { MarkButtons, PageCorner } from '../marks/MarkParts'
import { MarksLayer } from '../marks/MarksLayer'
import type { MarksView } from '../marks/MarksPanel'
import type { Box } from '../marks/place'
import type { Mark } from '../marks/useMarks'
import { useNotes } from '../marks/useNotes'
import type { BookSettings } from '../settings'
import { PageTurner, type TurnerHandle } from '../turn/PageTurner'
import type { EngineProps } from '../types'
import { useSize } from '../useSize'
import { RemoveCover } from '../RemoveCover'
import { ScrollProgress } from '../ScrollProgress'
import { BookSettingsPanel } from './BookSettingsPanel'
import { BookController, LONG_PRESS_MS, type Geometry, type WordHit } from './controller'
import { DictionaryCard } from './DictionaryCard'
import { fontFaceCss } from './fonts'
import { loadFoliate } from './foliate'
import { loadHref } from './open'
import { Sheet, SettingsHeader } from './PhoneUI'
import { SearchPanel, TocContent, TocDrawer } from './Panels'
import { BackFace, SpreadView, type LookProps } from './SpreadView'
import { useHintSupport } from './useHints'
import { SpeechBar } from './speech/SpeechBar'
import { useSpeech } from './speech/useSpeech'
import { bookCss, hintColor, hintInset, MARGINS, MEASURE, PHONE_MARGINS, deskOf, isDark, paperOf, withInk } from './style'
import './book.css'

/** Handlers the controller calls into; the viewer fills them in. */
type Hooks = { onKey: (e: KeyboardEvent) => void; onTap: () => void; onLink: (href: string) => void; onWord: (hit: WordHit) => void; onNotes: (ids: string[], x: number, y: number) => void }

type Load = { state: 'loading' } | { state: 'error'; unsupported: boolean } | { state: 'ready'; ctl: BookController }

export default function BookReader(props: EngineProps<BookSettings>) {
  const { t } = useTranslation()
  const { book, onExit } = props
  const [load, setLoad] = useState<Load>({ state: 'loading' })
  const [attempt, setAttempt] = useState(0)
  const hooks = useRef<Hooks>({ onKey: () => {}, onTap: () => {}, onLink: () => {}, onWord: () => {}, onNotes: () => {} })
  const register = useCallback((h: Hooks) => {
    hooks.current = h
  }, [])
  const position = useRef(props.onPosition)
  useEffect(() => {
    position.current = props.onPosition
  })

  useEffect(() => {
    let dead = false
    let made: BookController | null = null
    void (async () => {
      try {
        const foliate = await loadFoliate()
        // Revalidated: the file is browser-cached, and it changes when a page is removed from it.
        const res = await fetch(`/api/v1/books/${book.id}/file`, { credentials: 'same-origin', cache: 'no-cache' })
        if (!res.ok) throw new Error(`file ${res.status}`)
        const blob = await res.blob()
        if (dead) return
        const opened = await foliate.openBook(new File([blob], `${book.title}.${book.format}`))
        const ctl = await BookController.create({
          foliate,
          book: opened,
          onPosition: (cfi, fraction) => position.current(cfi, fraction),
          onLink: (href) => hooks.current.onLink(href),
          onKey: (e) => hooks.current.onKey(e),
          onTap: () => hooks.current.onTap(),
          onWord: (hit) => hooks.current.onWord(hit),
          onNotes: (ids, x, y) => hooks.current.onNotes(ids, x, y),
        })
        if (dead) return ctl.destroy()
        made = ctl
        setLoad({ state: 'ready', ctl })
      } catch (e) {
        console.warn('book failed to open', e)
        if (!dead) setLoad({ state: 'error', unsupported: e instanceof Error && e.message === 'fixed layout' })
      }
    })()
    return () => {
      dead = true
      made?.destroy()
    }
  }, [book.id, book.title, book.format, attempt])

  if (load.state === 'ready') return <Viewer {...props} ctl={load.ctl} register={register} />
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
        <p>{t(load.unsupported ? 'reader.book.fixedLayout' : 'reader.book.openError')}</p>
        <div className="rd-status-actions">
          {!load.unsupported && (
            <button
              onClick={() => {
                setLoad({ state: 'loading' })
                setAttempt((n) => n + 1)
              }}
            >{t('actions.retry')}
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

const MAX_PAGE = 720

/** The theme's stage, shadow and dot raster for the reader's own dark flag when it differs from the app's colour mode. */
function autoDesk(ink: boolean, dark: boolean): Record<string, string> {
  if (!ink) return { '--stage': dark ? '#121110' : '#e7e1d4', '--spread-shadow': dark ? '0 18px 50px rgb(0 0 0 / 0.6)' : '10px 14px 30px rgb(0 0 0 / 0.16)' }
  const c = dark ? 'var(--rd-ink-dark)' : 'var(--rd-ink-light)'
  return {
    '--stage': dark ? 'var(--rd-stage-dark)' : 'var(--rd-stage-light)',
    '--spread-shadow': `8px 8px 0 ${c}`,
    '--spread-border': `3px solid ${c}`,
    backgroundImage: `radial-gradient(color-mix(in srgb, ${c} 18%, transparent) 1.2px, transparent 1.4px)`,
  }
}

function openExternal(href: string) {
  if (/^(https?:|mailto:)/i.test(href)) window.open(href, '_blank', 'noopener,noreferrer')
}

function fmtMinutes(t: TFunction, m: number | null) {
  if (m === null) return ''
  const r = Math.round(m)
  if (r < 1) return t('reader.book.lessThanMinute')
  if (r < 60) return t('reader.book.minutes', { count: r })
  return t('reader.book.hoursMinutes', { h: Math.floor(r / 60), m: r % 60 })
}

function Viewer({ book, settings, initialLocator, onExit, marks, holdPosition, onFileChanged, ctl, register }: EngineProps<BookSettings> & { ctl: BookController; register: (h: Hooks) => void }) {
  const { t, i18n } = useTranslation()
  const reduce = useReducedMotion() ?? false
  const box = useRef<HTMLDivElement>(null)
  const park = useRef<HTMLDivElement>(null)
  const turner = useRef<TurnerHandle>(null)
  const root = useRef<HTMLDivElement>(null)
  const { w, h } = useSize(box)
  // The whole screen. The stage can be smaller (safe areas).
  const screen = useSize(root)
  // Height of the whole screen, for the sheets. They lie over the stage, which keeps its size.
  const viewH = typeof window === 'undefined' ? h : window.innerHeight
  const s = settings.values
  const rtl = ctl.rtl
  const ink = document.documentElement.dataset.theme === 'tusche'
  const dark = isDark(s)
  const paper = useMemo(() => withInk(paperOf({ paper: s.paper, customPaper: s.customPaper }, ink, dark), { ink: s.ink, customInk: s.customInk }), [s.paper, s.customPaper, s.ink, s.customInk, ink, dark])

  const [idx, setIdx] = useState(() => ctl.index)
  const [chrome, setChrome] = useState(false)
  const [panel, setPanel] = useState(false)
  const [panelFull, setPanelFull] = useState(false)
  const [drawer, setDrawer] = useState(false)
  const [search, setSearch] = useState(false)
  const [styled, setStyled] = useState(false)
  const [started, setStarted] = useState(false)
  const [scrub, setScrub] = useState<number | null>(null)
  const [picked, setPicked] = useState<{ hit: WordHit; stamp: string } | null>(null)
  const admin = atLeast(useAuth().data?.user?.role, 'admin')
  useSyncExternalStore(ctl.subscribe, ctl.version)

  // ---- layout ----
  // Fullscreen on a phone: the stage is the whole screen, the text stays out of the safe areas.
  const safe = useFullBleed()
  const full = safe !== null
  const paged = s.view === 'pages'
  // The phone layout: a narrow portrait screen. This is the only place that decides it.
  // Its height is judged by the whole screen, not the stage.
  const phone = w > 0 && w < 700 && screen.h >= w
  let cols: 1 | 2 = s.columns === 'two' ? 2 : s.columns === 'one' ? 1 : w >= 900 && w > h ? 2 : 1
  if (phone || !paged) cols = 1
  // foliate switches to one column in a portrait box; do not ask for two there.
  if (cols === 2 && Math.min(Math.floor(w / 2), MAX_PAGE) * 2 <= h + 4) cols = 1
  const canColumns = !phone
  const pageW = Math.floor(Math.min(w / cols, full ? Infinity : cols === 2 ? MAX_PAGE : MAX_PAGE + 40))
  const padX = phone ? PHONE_MARGINS[s.margins] : Math.round(MARGINS[s.margins] * Math.min(1, pageW / 640))
  // The margin is measured from the inner edge of the page-edge stacks (widest 14px) and, on the phone, of the book edge (6px).
  const edges = s.gutter && paged
  const edgeL = edges ? (phone ? 6 : 14) : 0
  // Two columns keep the same room on both sides, so that the gap between them stays in the middle.
  const safeL = safe ? (cols === 2 ? Math.max(safe.left, safe.right) : safe.left) : 0
  const safeR = safe ? (cols === 2 ? safeL : safe.right) : 0
  const inL = edgeL + safeL
  const inR = (edges ? 14 : 0) + safeR
  const padY = paged ? Math.min(80, Math.max(36, Math.round(h * 0.1))) : 24
  // On the whole screen the text starts just below the cutout and ends just above the page number.
  const padTop = safe && paged ? Math.max(28, Math.round(safe.top) + 12) : padY
  const padBottom = safe && paged ? Math.round(safe.bottom) + 40 : padY
  const geo: Geometry | null = useMemo(
    () => (w > 0 && h > 0 ? { mode: paged ? 'pages' : 'scroll', cols, pageW, pageH: h, padX, padTop, padBottom, inL, inR, measure: Math.min(MEASURE[s.margins], Math.max(200, w - safeL - safeR - 2 * 16)) } : null),
    [w, h, paged, cols, pageW, padX, padTop, padBottom, inL, inR, safeL, safeR, s.margins],
  )

  useLayoutEffect(() => {
    ctl.attach(park.current!)
  }, [ctl])
  useLayoutEffect(() => {
    if (geo) ctl.setGeometry(geo)
  }, [ctl, geo])

  // Word hints: on if chosen and the dictionary of the book's language has the frequency data.
  const support = useHintSupport(ctl.bookLang())
  const hintsOn = s.hints && support.state === 'ok'
  const hintLevel = s.hintLevel
  const hintInk = hintColor(paper)
  useEffect(() => {
    ctl.setHints(hintsOn ? { lang: support.lang, level: hintLevel, color: hintInk } : null)
  }, [ctl, hintsOn, support.lang, hintLevel, hintInk])

  // Fonts are fetched on demand; until they arrive the previous font stays.
  const { font, fontSize, lineSpacing, justify, hyphenation } = s
  useEffect(() => {
    let dead = false
    const apply = (face: string) => {
      if (dead) return
      ctl.setTopInset(hintsOn ? hintInset(fontSize) : 0)
      ctl.setStyles(bookCss({ font, fontSize, lineSpacing, justify, hyphenation } as BookSettings, paper, face, hintsOn))
      setStyled(true)
    }
    fontFaceCss(font).then(apply, () => apply(''))
    return () => {
      dead = true
    }
  }, [ctl, font, fontSize, lineSpacing, justify, hyphenation, paper, hintsOn])

  const first = useRef(true)
  useEffect(() => {
    if (!geo || !styled || !first.current) return
    first.current = false
    void ctl.start(initialLocator).then(() => setStarted(true))
  }, [ctl, geo, styled, initialLocator])

  // ---- reading aloud ----
  const speechBar = useRef<HTMLDivElement>(null)
  const speech = useSpeech(ctl, {
    bookId: book.id,
    title: book.title,
    author: book.authors.map((a) => a.name).join(', '),
    paged,
    turn: () => turner.current?.turn(1),
    floor: () => speechBar.current?.getBoundingClientRect().top,
  })

  // ---- chrome ----
  const toggleChrome = useCallback(() => {
    setChrome((c) => !c)
    setPanel(false)
  }, [])
  const closeAll = useCallback(() => {
    setPanel(false)
    setDrawer(false)
    setSearch(false)
  }, [])
  const anyOpen = panel || drawer || search

  // ---- bookmarks and notes ----
  const notes = useNotes(marks)
  const { open: openTarget } = notes
  const noting = notes.target !== null
  useEffect(() => ctl.setMarks(marks.bookmarks, marks.notes), [ctl, marks.bookmarks, marks.notes])
  // The highlight is an SVG attribute, which takes no var(): read the theme's signal colour.
  const markInk = ink ? getComputedStyle(document.documentElement).getPropertyValue('--accent').trim() : dark ? '#e0827a' : '#8f2a2a'
  useEffect(() => ctl.setMarkColor(markInk), [ctl, markInk])
  const openNotes = useCallback((ids: string[], anchor?: Box) => openTarget({ type: 'open', ids, anchor }), [openTarget])
  const openNotesAt = (ids: string[], x: number, y: number) => openNotes(ids, { left: x, right: x, top: y - 10, bottom: y + 10 })
  const onSpread = ctl.marksOn(ctl.slotOf(ctl.index))
  const toggleBookmark = () => notes.toggleBookmark(onSpread.bookmarks.map((m) => m.mark), ctl.position())
  const newNote = () => {
    const spot = ctl.position()
    if (!spot || !started) return
    closeAll()
    // On a phone the sheet covers the lower half: the bars would leave nothing of the page.
    if (phone) setChrome(false)
    openTarget({ type: 'new', spot })
  }

  // ---- dictionary ----
  // The card is anchored to the word: it belongs to the layout and position it was opened in, and is gone when they change.
  const stamp = `${JSON.stringify(geo)}|${font}|${fontSize}|${lineSpacing}|${justify}|${hyphenation}|${hintsOn}|${paged ? '' : ctl.info.fraction}`
  const word = picked && picked.stamp === stamp ? picked.hit : null
  const closeWord = useCallback(() => setPicked(null), [])
  const noteWord = (hit: WordHit) => {
    const spot = ctl.position()
    if (!spot) return
    closeWord()
    // The card stands clear of the sentence; if that is too tall, at least of the word.
    const rect = hit.passage('sentence')?.rect
    openTarget({ type: 'new', spot, source: hit, anchor: rect && rect.bottom - rect.top < window.innerHeight * 0.45 ? rect : hit.rect })
  }
  const openWord = (hit: WordHit) => setPicked({ hit, stamp })
  // The word stays highlighted in the page while its card is open.
  useEffect(() => {
    if (!word) return
    word.mark()
    return () => word.clear()
  }, [word])
  // A word picked in a paged spread: the page turner asks, the controller finds the word under the finger or pointer.
  const pickWord = (e: { clientX: number; clientY: number }) => {
    const hit = ctl.wordAt(e.clientX, e.clientY)
    if (hit) openWord(hit)
    return !!hit
  }

  // What is opened over the page is read or typed in: the voice waits, and does not go on by itself.
  const covered = !!word || noting || anyOpen
  const { pause } = speech
  useEffect(() => {
    if (covered) pause()
  }, [covered, pause])

  // 'auto' turns out as slide for one column, so the phone needs no special case.
  const mode = s.pageTurn
  const nav = ctl.nav
  const turn = (d: number) => (paged ? turner.current?.turn(d) : ctl.scrollBy(d > 0 ? 1 : -1))

  // The handlers see the latest state through this; keys from the page and from inside the book's
  // iframes (scroll mode) end up in the same place.
  const onKey = (e: KeyboardEvent) => {
    if (noting || e.defaultPrevented || e.ctrlKey || e.metaKey || e.altKey) return
    if (e.key === 'Escape') {
      if (word) closeWord()
      else if (anyOpen) closeAll()
      else if (chrome) setChrome(false)
      else if (speech.open) speech.close()
      else return
      e.preventDefault()
      return
    }
    const el = e.target as HTMLElement
    if (el.closest?.('input, textarea, select, [role="dialog"], button')) return
    if (e.key === 'm' || e.key === 'M') return toggleChrome()
    if (e.key === 'f' || e.key === 'F') {
      if (!e.repeat) toggleFullscreen()
      return
    }
    const next = () => turn(1)
    const prev = () => turn(-1)
    switch (e.key) {
      case 'b':
      case 'B':
        if (!e.repeat) toggleBookmark()
        break
      case 'r':
      case 'R':
        if (!speech.available) return
        if (!e.repeat) speech.toggle()
        break
      case 'n':
      case 'N':
        newNote()
        break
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
      default:
        return
    }
    e.preventDefault()
  }
  const handlers = useRef<Hooks>({ onKey, onTap: toggleChrome, onLink: openExternal, onWord: openWord, onNotes: openNotesAt })
  useEffect(() => {
    handlers.current = { onKey, onTap: toggleChrome, onLink: openExternal, onWord: openWord, onNotes: openNotesAt }
    register({ onKey: (e) => handlers.current.onKey(e), onTap: () => handlers.current.onTap(), onLink: (h) => handlers.current.onLink(h), onWord: (w) => handlers.current.onWord(w), onNotes: (ids, x, y) => handlers.current.onNotes(ids, x, y) })
  })
  useEffect(() => {
    const on = (e: KeyboardEvent) => handlers.current.onKey(e)
    window.addEventListener('keydown', on)
    return () => window.removeEventListener('keydown', on)
  }, [])

  // Mouse wheel turns pages (one per gesture burst).
  const lastWheel = useRef(0)
  const onWheel = (e: WheelEvent) => {
    if (!paged || anyOpen || noting || Math.abs(e.deltaY) + Math.abs(e.deltaX) < 8) return
    const now = performance.now()
    if (now - lastWheel.current < 450) return
    lastWheel.current = now
    turn(e.deltaY + e.deltaX > 0 ? 1 : -1)
  }

  // ---- a second cover on page 2 ----
  const second = book.format === 'epub' ? ctl.book.secondCover : undefined
  const picture = (href: string) => () => loadHref(ctl.book, href)

  // ---- derived texts ----
  const info = ctl.info
  const pct = useMemo(() => new Intl.NumberFormat(i18n.language, { style: 'percent' }), [i18n.language])
  const statusText = useCallback(
    (fraction: number, minutes: number | null) => (s.statusLine === 'percent' ? pct.format(fraction) : t('reader.book.timeLeftShort', { time: fmtMinutes(t, minutes) })),
    [s.statusLine, pct, t],
  )
  const look: LookProps = useMemo(
    () => ({ phone, spine: Math.max(0, edgeL + padX - 2), inL, inR, cols, rtl, gutter: s.gutter, ink, dark: paper.dark, status: s.statusLine, statusText, padY: padTop, onNotes: openNotes }),
    [phone, padX, padTop, edgeL, inL, inR, cols, rtl, s.gutter, ink, paper.dark, s.statusLine, statusText, openNotes],
  )
  const pageLabel =
    info.totalPages > 0 ? (info.pageEnd > info.page ? t('reader.book.pageTwo', { a: info.page, b: info.pageEnd, total: info.totalPages }) : t('reader.book.pageOne', { n: info.page, total: info.totalPages })) : ''

  // The paper and the text colour of the book; the bars and panels follow the app theme.
  const desk = deskOf(s, dark)
  // The theme's own background follows the app's colour mode; with the reader switched the other way it is swapped here.
  const mismatch = dark !== (document.documentElement.dataset.mode === 'dark')
  const style = {
    '--rd-page': paper.bg,
    '--rd-ink': paper.fg,
    ...(safe ? { '--rd-cut': `${safe.top}px` } : null),
    ...(desk ? { '--stage': desk, backgroundImage: 'none' } : mismatch ? autoDesk(ink, dark) : null),
  } as CSSProperties

  const fraction = scrub ?? Math.round(info.fraction * 1000)
  const strip = !paged && s.statusLine !== 'off'
  const ticks = ctl.ticks()
  const pageText = (m: Pick<Mark, 'percent'>) => {
    const n = ctl.pageAt(m.percent)
    return n > 0 ? t('reader.cp.pageN', { n }) : pct.format(m.percent)
  }
  const view: MarksView = {
    marks,
    pageText,
    onJump: (m) => {
      setDrawer(false)
      setChrome(false)
      void ctl.jumpToMark(m)
    },
    onOpenNote: (m) => openTarget({ type: 'open', ids: [m.id] }),
  }
  const commitScrub = () => {
    if (scrub === null) return
    const v = scrub
    setScrub(null)
    void ctl.jump({ fraction: v / 1000 })
  }

  return (
    <div ref={root} className="reader bk" data-phone={phone} data-dark={paper.dark} data-chrome={chrome} data-tuck={chrome} data-view={s.view} data-full={full || undefined} data-dir={rtl ? 'rtl' : 'ltr'} style={style}>
      <div ref={box} className="rd-stage bk-stage" data-strip={strip} onWheel={onWheel}>
        <div ref={park} className="bk-park" aria-hidden="true" />
        {!started && <div className="bk-opening" aria-busy="true" />}
        {geo &&
          (paged ? (
            <PageTurner
              ref={turner}
              inplace
              renderAll
              count={(nav.next ? idx + 1 : idx) + 1}
              first={nav.prev ? idx - 1 : idx}
              index={idx}
              cellKey={(i) => ctl.slotOf(i)}
              onIndexChange={(i) => {
                const own = speech.turnsTo(i)
                closeWord()
                ctl.turned(i)
                setIdx(i)
                if (phone && !own) setChrome(false)
              }}
              rtl={rtl}
              mode={mode}
              reducedMotion={reduce}
              slots={() => cols}
              pageW={pageW}
              pageH={h}
              renderSpread={(i) => <SpreadView ctl={ctl} id={ctl.slotOf(i)} look={look} />}
              renderFace={(i, side) => <BackFace ctl={ctl} to={i} side={side} pageW={pageW} look={look} />}
              gutter={s.gutter && cols === 2}
              onTap={(e) => {
                const l = ctl.linkAt(e.clientX, e.clientY)
                if (l) {
                  ctl.followLink(l.index, l.href)
                  return true
                }
                const ids = ctl.notesAt(e.clientX, e.clientY)
                if (ids.length) openNotesAt(ids, e.clientX, e.clientY)
                return ids.length > 0
              }}
              onLongPress={pickWord}
              longPressMs={LONG_PRESS_MS}
              onDoubleTap={pickWord}
              isWord={(e) => ctl.wordAt(e.clientX, e.clientY) !== null}
              onMiddleTap={toggleChrome}
              blocked={anyOpen || noting}
              onBlockedTap={closeAll}
              labels={{ prev: t('reader.prevPage'), next: t('reader.nextPage') }}
            />
          ) : (
            <>
              <ScrollHost ctl={ctl} />
              {/* The scrolled text has no page to put a marker on: it stays in the corner while such a note is in view. */}
              <PageCorner side="right" bookmarked={false} notes={onSpread.notes.map((m) => m.mark.id)} onNotes={openNotes} />
            </>
          ))}
        {/* Also before the first position is shown (under .bk-opening): the text must not be laid out twice. */}
        {strip && <ScrollProgress fraction={info.fraction} watch={ctl.onScrollFraction} text={s.statusLine === 'time' ? t('reader.book.timeLeftShort', { time: fmtMinutes(t, info.minutesBook) }) : undefined} rtl={rtl} onTap={toggleChrome} />}
      </div>

      {phone ? (
        <Sheet snap={drawer ? 'full' : 'closed'} onSnap={(sn) => setDrawer(sn !== 'closed')} snaps={['closed', 'full']} viewH={viewH} label={t('reader.book.toc.title')} top={null}>
          <TocContent view={view} open={drawer} totalPages={info.totalPages} items={ctl.toc} currentId={info.chapterId} onClose={() => setDrawer(false)} onSelect={(it) => { setDrawer(false); setChrome(false); void ctl.jump(it.href) }} />
        </Sheet>
      ) : null}
      {phone && (
        <Sheet
          snap={!panel ? 'closed' : panelFull ? 'full' : 'half'}
          onSnap={(sn) => {
            setPanel(sn !== 'closed')
            setPanelFull(sn === 'full')
          }}
          snaps={['closed', 'half', 'full']}
          viewH={viewH}
          label={t('reader.settings.title')}
          top={<SettingsHeader api={settings} />}
        >
          <BookSettingsPanel api={settings} ink={ink} bookLang={ctl.bookLang()} phone canColumns={false} canGutter />
        </Sheet>
      )}
      <TocDrawer
        view={view}
        open={drawer && !phone}
        onClose={() => setDrawer(false)}
        items={ctl.toc}
        currentId={info.chapterId}
        onSelect={(it) => {
          setDrawer(false)
          setChrome(false)
          void ctl.jump(it.href)
        }}
      />
      <SearchPanel
        open={search && chrome}
        onClose={() => setSearch(false)}
        run={(q, onGroup, onProgress) => ctl.search(q, onGroup, onProgress)}
        onSelect={(cfi) => {
          setSearch(false)
          setChrome(false)
          void ctl.jump(cfi)
        }}
        onClear={() => ctl.clearSearch()}
      />

      <AnimatePresence>
        {word && (
          <div key="dict" className="bk-dict-layer">
            <div className="bk-dict-scrim" onPointerDown={closeWord} onWheel={closeWord} aria-hidden="true" />
            <DictionaryCard hit={word} bookLang={word.lang} admin={admin} phone={screen.w > 0 && screen.w <= 600} onClose={closeWord} onNote={() => noteWord(word)} />
          </div>
        )}
      </AnimatePresence>
      <MarksLayer marks={marks} notes={notes} pageText={pageText} />
      {second && (
        <RemoveCover
          book={book}
          offered={started && ctl.section === second.index}
          visible={chrome && !anyOpen && !noting && !word}
          keep={second.keepSrc === null ? null : picture(second.keepSrc)}
          drop={picture(second.src)}
          body={() => ({ doc: second.doc })}
          locator={() => ctl.position()?.locator ?? ''}
          holdPosition={holdPosition}
          onFileChanged={onFileChanged}
        />
      )}

      <SpeechBar ref={speechBar} speech={speech} chrome={chrome} />

      <Chrome
        visible={chrome}
        hideSettings={phone}
        title={book.title}
        subtitle={info.chapter ?? undefined}
        backText={t('reader.back')}
        backLabel={t('reader.backLabel')}
        onBack={onExit}
        settingsLabel={t('reader.settings.title')}
        settingsOpen={panel && !phone}
        onNightOpen={closeAll}
        onSettings={() => {
          setPanel((p) => !p)
          setSearch(false)
        }}
        toggleLabel={t('reader.toggleMenu')}
        closeLabel={t('reader.book.close')}
        onToggle={toggleChrome}
        leading={phone ? undefined : (
          <button type="button" className="btn icon rd-ib" aria-label={t('reader.book.toc.title')} aria-haspopup="dialog" aria-expanded={drawer} data-on={drawer} onClick={() => { setDrawer((d) => !d); setPanel(false); setSearch(false) }}>
            <IconList />
          </button>
        )}
        actions={
          <>
            {!phone && <button type="button" className="btn icon rd-ib" aria-label={t('reader.book.search.title')} aria-haspopup="dialog" aria-expanded={search} data-on={search} onClick={() => { setSearch((v) => !v); setPanel(false); setDrawer(false) }}>
              <IconSearch />
            </button>}
            {!phone && speech.available && (
              <button type="button" className="btn icon rd-ib" aria-label={t('reader.book.speech.title')} title={t('reader.book.speech.title')} aria-pressed={speech.open} onClick={(e) => { if (e.detail > 0) e.currentTarget.blur(); if (speech.open) speech.close(); else speech.start() }}>
                <IconSpeak />
              </button>
            )}
            <MarkButtons active={onSpread.bookmarks.length > 0} onBookmark={toggleBookmark} onNote={newNote} noteOpen={noting} />
          </>
        }
        panel={phone ? null : <BookSettingsPanel api={settings} ink={ink} bookLang={ctl.bookLang()} canColumns={canColumns} canGutter={cols === 2} />}
        bottom={
          phone ? (
            <div className="bk-bottom bk-pbottom">
              <div className="bk-pmeta">
                <span>{info.minutesChapter !== null ? t('reader.book.timeLeftChapter', { time: fmtMinutes(t, info.minutesChapter) }) : ''}</span>
                <span className="bk-strong">{info.totalPages > 0 ? t('reader.book.phonePage', { n: info.page, total: info.totalPages }) : ''}</span>
              </div>
              <div className="bk-track">
                {scrub !== null && (
                  <div className="bk-bubble" style={{ left: `${Math.min(88, Math.max(12, scrub / 10))}%` }} role="status">
                    <strong>{info.totalPages > 0 ? t('reader.book.phonePage', { n: Math.max(1, Math.round((scrub / 1000) * info.totalPages)), total: info.totalPages }) : pct.format(scrub / 1000)}</strong>
                    <span>{[...ctl.toc].reverse().find((c) => c.fraction >= 0 && c.fraction * 1000 <= scrub + 0.5)?.label ?? ''}</span>
                  </div>
                )}
                <input
                  type="range"
                  className="rd-range"
                  dir={rtl ? 'rtl' : 'ltr'}
                  aria-label={t('reader.position')}
                  aria-valuetext={pct.format(fraction / 1000)}
                  min={0}
                  max={1000}
                  value={fraction}
                  style={{ '--fill': `${fraction / 10}%` } as CSSProperties}
                  onChange={(e) => setScrub(Number(e.target.value))}
                  onPointerUp={commitScrub}
                  onKeyUp={commitScrub}
                  onBlur={commitScrub}
                />
                <div className="bk-ticks" aria-hidden="true">
                  {ticks.map((f) => (
                    <i key={f} style={{ [rtl ? 'right' : 'left']: `${f * 100}%` }} />
                  ))}
                </div>
              </div>
              <div className="bk-toolbar" data-count={speech.available ? 5 : 4}>
                <button type="button" onClick={() => { setDrawer(true); setChrome(false) }}>
                  <IconList />
                  <span>{t('reader.book.toc.title')}</span>
                </button>
                <button type="button" onClick={() => setSearch((v) => !v)}>
                  <IconSearch />
                  <span>{t('reader.book.search.short')}</span>
                </button>
                <NightButton toolbar />
                <button type="button" onClick={() => { setPanel(true); setPanelFull(false); setChrome(false) }}>
                  <IconSliders />
                  <span>{t('reader.book.display')}</span>
                </button>
                {speech.available && (
                  <button type="button" aria-pressed={speech.open} onClick={() => { if (speech.open) speech.close(); else speech.start(); setChrome(false) }}>
                    <IconSpeak />
                    <span>{t('reader.book.speech.title')}</span>
                  </button>
                )}
              </div>
            </div>
          ) : (
          <div className="bk-bottom">
            <div className="bk-track">
              <input
                type="range"
                className="rd-range"
                dir={rtl ? 'rtl' : 'ltr'}
                aria-label={t('reader.position')}
                aria-valuetext={pct.format(fraction / 1000)}
                min={0}
                max={1000}
                value={fraction}
                style={{ '--fill': `${fraction / 10}%` } as CSSProperties}
                onChange={(e) => setScrub(Number(e.target.value))}
                onPointerUp={commitScrub}
                onKeyUp={commitScrub}
                onBlur={commitScrub}
              />
              <div className="bk-ticks" aria-hidden="true">
                {ticks.map((f) => (
                  <i key={f} style={{ [rtl ? 'right' : 'left']: `${f * 100}%` }} />
                ))}
              </div>
            </div>
            <div className="bk-cols">
              <div className="bk-col bk-col-l">
                <span className="bk-strong">{info.chapter ?? ''}</span>
                <span>{info.minutesChapter !== null ? t('reader.book.timeLeftChapter', { time: fmtMinutes(t, info.minutesChapter) }) : ''}</span>
              </div>
              <div className="bk-col bk-col-m">
                <span className="bk-strong">{pageLabel}</span>
              </div>
              <div className="bk-col bk-col-r">
                <span className="bk-strong">{pct.format(scrub !== null ? scrub / 1000 : info.fraction)}</span>
                <span>{info.minutesBook !== null ? t('reader.book.timeLeftBook', { time: fmtMinutes(t, info.minutesBook) }) : ''}</span>
              </div>
            </div>
          </div>
          )
        }
      />
    </div>
  )
}

/** The one paginator in scroll mode. */
function ScrollHost({ ctl }: { ctl: BookController }) {
  const host = useRef<HTMLDivElement>(null)
  useLayoutEffect(() => {
    const id = ctl.slotOf(ctl.index)
    ctl.mount(id, host.current!)
    return () => ctl.unmount(id)
  }, [ctl])
  return <div ref={host} className="bk-scroll" />
}
