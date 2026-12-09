import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ColorPicker } from '../ColorPicker'
import { FONTS, type BookSettings, type Desk, type Ink, type Paper, type Scope } from '../settings'
import { ScopeSeg, Section, Seg, Slider, Switch, Tiles } from '../ui'
import type { ReaderSettingsApi } from '../useReaderSettings'
import { FONT_DEFS } from './fonts'
import { effectiveMode, modeReady, useHintSupport } from './useHints'
import { FONT_SIZES, DESK_DARK, DESK_DEFS, deskOf, INK_DARK, INK_DEFS, inkOf, isDark, luminance, paperOf, PAPER_DEFS } from './style'

const ICON = {
  pages: 'M4 5h7v14H4zM13 5h7v14h-7z',
  scroll: 'M8 3h8v18H8zM8 9h8M8 15h8',
  auto: 'M12 3v3M12 18v3M3 12h3M18 12h3M6 6l2 2M16 16l2 2M18 6l-2 2M8 16l-2 2',
  curl: 'M5 5h9l5 5v9H5zM14 5v5h5',
  slide: 'M4 12h13M13 7l5 5-5 5',
  off: 'M12 4a8 8 0 100 16 8 8 0 000-16zM6.3 6.3l11.4 11.4',
}

type Picking = 'paper' | 'ink' | 'desk' | null

/**
 * Display settings of reflowable books, with the choice where a change applies. The side panel of the
 * wide layout and the phone sheet use the same content; the sheet at half height shows the essentials.
 */
export function BookSettingsPanel({ api, ink, bookLang, canColumns, canGutter, essentials, onMore, phone }: { api: ReaderSettingsApi<BookSettings>; ink: boolean; bookLang: string; canColumns: boolean; canGutter: boolean; essentials?: boolean; onMore?: () => void; phone?: boolean }) {
  const { t, i18n } = useTranslation()
  const [picking, setPicking] = useState<Picking>(null)
  const s = api.values
  const set = api.update
  const paged = s.view === 'pages'
  const scopes: { value: Scope; label: string }[] = [
    { value: 'type', label: t('reader.scope.books') },
    ...(api.hasSeries ? [{ value: 'series' as Scope, label: t('reader.scope.series') }] : []),
    { value: 'book', label: t('reader.scope.bookOnly') },
  ]
  const papers = Object.keys(PAPER_DEFS) as Exclude<Paper, 'custom'>[]
  const dark = isDark(s)
  const custom = paperOf({ paper: 'custom', customPaper: s.customPaper }, ink, dark)
  const current = paperOf(s, ink, dark)
  const customInk = inkOf({ ink: 'custom', customInk: s.customInk }, current.dark) ?? s.customInk
  const inkNames = Object.keys(INK_DEFS) as Exclude<Ink, 'auto' | 'custom'>[]
  const deskNames = Object.keys(DESK_DEFS) as Exclude<Desk, 'auto' | 'custom'>[]
  const paperName = t(`reader.book.paper.${s.paper}`)
  const support = useHintSupport(bookLang)
  const hintsOk = modeReady(s.hintMode, support)
  const translating = effectiveMode(s.hintMode, support) === 'translate'
  const language = (code: string) => new Intl.DisplayNames([i18n.language], { type: 'language' }).of(code) ?? code
  // Why the hints of the chosen mode cannot be made (if they cannot).
  const hintNote = (() => {
    const wait = support.state === 'loading' || support.translate === 'loading'
    if (hintsOk || wait) return t('reader.book.hints.note')
    if (!translating) return t(support.state === 'reinstall' ? 'reader.book.hints.reinstall' : 'reader.book.hints.missing', { language: language(support.lang) })
    switch (support.translate) {
      case 'target-reinstall':
        return t('reader.book.hints.translateReinstall', { language: language(support.target) })
      case 'book-missing':
        return t('reader.book.hints.missing', { language: language(support.lang) })
      case 'book-reinstall':
        return t('reader.book.hints.reinstall', { language: language(support.lang) })
      default:
        return t('reader.book.hints.missing', { language: language(support.target) })
    }
  })()
  // The one-row font strip fades out at the edge(s) where more cards are hidden.
  const strip = useRef<HTMLDivElement>(null)
  const [fade, setFade] = useState('end')
  useEffect(() => {
    const el = strip.current
    if (!el || !essentials) return
    const update = () => {
      const more = el.scrollWidth - el.clientWidth
      const next = more <= 2 ? 'none' : el.scrollLeft <= 2 ? 'end' : el.scrollLeft >= more - 2 ? 'start' : 'both'
      setFade(next)
    }
    update()
    el.addEventListener('scroll', update, { passive: true })
    const ro = new ResizeObserver(update)
    ro.observe(el)
    return () => {
      el.removeEventListener('scroll', update)
      ro.disconnect()
    }
  }, [essentials])
  const toggle = (which: Exclude<Picking, null>) => setPicking((p) => (p === which ? null : which))

  return (
    <div className="rd-panel">
      {!essentials && !phone && (
        <Section label={t('reader.scope.label')}>
          <ScopeSeg label={t('reader.scope.label')} value={api.scope} onChange={api.setScope} options={scopes} />
          {api.overridden[api.scope] && (
            <button type="button" className="rd-link" onClick={api.reset}>
              {t(api.scope === 'type' ? 'reader.scope.resetType' : 'reader.scope.reset')}
            </button>
          )}
        </Section>
      )}

      <Section label={t('reader.book.font.label')} value={t(`reader.book.font.${s.font}`)}>
        <div ref={strip} className={essentials ? 'rd-fonts scroll' : 'rd-fonts'} data-fade={essentials ? fade : undefined}>
          {FONTS.map((f) => (
            <button key={f} type="button" className="rd-font" aria-pressed={s.font === f} aria-label={t(`reader.book.font.${f}`)} title={t(`reader.book.font.${f}`)} onClick={() => set({ font: f })}>
              <span className="aa" style={{ fontFamily: FONT_DEFS[f].family || 'Georgia, serif' }}>Aa</span>
              <span className="nm">{t(`reader.book.font.${f}`)}</span>
            </button>
          ))}
        </div>
      </Section>

      <Slider
        label={t('reader.book.size')}
        value={s.fontSize}
        min={0}
        max={FONT_SIZES.length - 1}
        onChange={(fontSize) => set({ fontSize })}
        format={(v) => t('reader.book.sizeValue', { px: FONT_SIZES[v] })}
        ends={[<span key="a" className="rd-end" style={{ fontSize: 12 }} aria-hidden="true">A</span>, <span key="b" className="rd-end" style={{ fontSize: 20 }} aria-hidden="true">A</span>]}
      />

      <Switch label={t('reader.book.dark.label')} hint={t('reader.book.dark.hint')} checked={dark} onChange={(v) => set({ dark: v ? 'on' : 'off' })} />

      <Section label={t('reader.book.paper.label')} value={paperName}>
        <div className="rd-papers">
          {papers.map((p) => {
            const d = paperOf({ paper: p, customPaper: s.customPaper }, ink, dark)
            return <button key={p} type="button" className="rd-paper" aria-pressed={s.paper === p} title={t(`reader.book.paper.${p}`)} aria-label={t(`reader.book.paper.${p}`)} style={{ background: d.bg, color: d.fg }} onClick={() => set({ paper: p })} />
          })}
          <button
            type="button"
            className="rd-paper rd-custom"
            aria-pressed={s.paper === 'custom'}
            aria-expanded={picking === 'paper'}
            title={t('reader.book.paper.custom')}
            aria-label={t('reader.book.paper.custom')}
            style={s.paper === 'custom' ? { background: custom.bg, color: custom.fg } : undefined}
            onClick={() => {
              if (s.paper !== 'custom') set({ paper: 'custom' })
              toggle('paper')
            }}
          >
            <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" aria-hidden="true">
              <path d="M12 5v14M5 12h14" />
            </svg>
          </button>
        </div>
        {picking === 'paper' && <ColorPicker value={s.customPaper} onChange={(customPaper) => set({ paper: 'custom', customPaper })} onDone={() => setPicking(null)} />}
      </Section>

      <Section label={t('reader.book.desk.label')} value={t(`reader.book.desk.${s.desk}`).replace(/ \(.*\)$/, '')}>
        <div className="rd-papers">
          <button type="button" className="rd-paper rd-auto" aria-pressed={s.desk === 'auto'} title={t('reader.book.desk.auto')} aria-label={t('reader.book.desk.auto')} style={{ background: 'var(--stage)', color: 'var(--fg)' }} onClick={() => set({ desk: 'auto' })}>
            <span aria-hidden="true">A</span>
          </button>
          {deskNames.map((k) => (
            <button key={k} type="button" className="rd-paper" aria-pressed={s.desk === k} title={t(`reader.book.desk.${k}`)} aria-label={t(`reader.book.desk.${k}`)} style={{ background: (dark ? DESK_DARK : DESK_DEFS)[k], color: dark ? '#f4f1ea' : '#111111' }} onClick={() => set({ desk: k })} />
          ))}
          <button
            type="button"
            className="rd-paper rd-custom"
            aria-pressed={s.desk === 'custom'}
            aria-expanded={picking === 'desk'}
            title={t('reader.book.desk.custom')}
            aria-label={t('reader.book.desk.custom')}
            style={s.desk === 'custom' ? { background: deskOf(s, dark) ?? s.customDesk, color: dark ? '#f4f1ea' : '#111111', mixBlendMode: 'normal' } : undefined}
            onClick={() => {
              if (s.desk !== 'custom') set({ desk: 'custom' })
              toggle('desk')
            }}
          >
            <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" aria-hidden="true">
              <path d="M12 5v14M5 12h14" />
            </svg>
          </button>
        </div>
        {picking === 'desk' && <ColorPicker value={s.customDesk} onChange={(customDesk) => set({ desk: 'custom', customDesk })} onDone={() => setPicking(null)} />}
      </Section>

      {!essentials && (
      <Section label={t('reader.book.ink.label')} value={t(`reader.book.ink.${s.ink}`).replace(/ \(.*\)$/, '')}>
        <div className="rd-papers">
          <button type="button" className="rd-paper rd-auto" aria-pressed={s.ink === 'auto'} title={t('reader.book.ink.auto')} aria-label={t('reader.book.ink.auto')} style={{ background: current.bg, color: current.fg }} onClick={() => set({ ink: 'auto' })}>
            <span aria-hidden="true">A</span>
          </button>
          {inkNames.map((k) => (
            <button key={k} type="button" className="rd-paper rd-inkdot" aria-pressed={s.ink === k} title={t(`reader.book.ink.${k}`)} aria-label={t(`reader.book.ink.${k}`)} style={{ background: (current.dark ? INK_DARK : INK_DEFS)[k], color: luminance((current.dark ? INK_DARK : INK_DEFS)[k]) > 0.4 ? '#111111' : '#ffffff' }} onClick={() => set({ ink: k })} />
          ))}
          <button
            type="button"
            className="rd-paper rd-custom"
            aria-pressed={s.ink === 'custom'}
            aria-expanded={picking === 'ink'}
            title={t('reader.book.ink.custom')}
            aria-label={t('reader.book.ink.custom')}
            style={s.ink === 'custom' ? { background: customInk, color: luminance(customInk) > 0.4 ? '#111111' : '#ffffff', mixBlendMode: 'normal' } : undefined}
            onClick={() => {
              if (s.ink !== 'custom') set({ ink: 'custom' })
              toggle('ink')
            }}
          >
            <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" aria-hidden="true">
              <path d="M12 5v14M5 12h14" />
            </svg>
          </button>
        </div>
        {picking === 'ink' && <ColorPicker value={s.customInk} onChange={(customInk) => set({ ink: 'custom', customInk })} onDone={() => setPicking(null)} />}
      </Section>
      )}

      {essentials ? (
        <button type="button" className="btn rd-more" onClick={onMore}>
          {t('reader.book.phone.allSettings')}
        </button>
      ) : (
        <>
          <Seg
            label={t('reader.book.spacing.label')}
            value={s.lineSpacing}
            onChange={(lineSpacing) => set({ lineSpacing })}
            options={[
              { value: 'tight', label: t('reader.book.spacing.tight') },
              { value: 'normal', label: t('reader.book.spacing.normal') },
              { value: 'wide', label: t('reader.book.spacing.wide') },
            ]}
          />
          <Seg
            label={t('reader.book.margins.label')}
            value={s.margins}
            onChange={(margins) => set({ margins })}
            options={[
              { value: 'narrow', label: t('reader.book.margins.narrow') },
              { value: 'normal', label: t('reader.book.margins.normal') },
              { value: 'wide', label: t('reader.book.margins.wide') },
            ]}
          />
          <Tiles
            label={t('reader.book.view.label')}
            value={s.view}
            onChange={(view) => set({ view })}
            options={[
              { value: 'pages', label: t('reader.book.view.pages'), icon: ICON.pages },
              { value: 'scroll', label: t('reader.book.view.scroll'), icon: ICON.scroll },
            ]}
          />
          {paged && canColumns && !phone && (
            <Seg
              label={t('reader.book.columns.label')}
              value={s.columns}
              onChange={(columns) => set({ columns })}
              options={[
                { value: 'auto', label: t('reader.book.columns.auto') },
                { value: 'one', label: t('reader.book.columns.one') },
                { value: 'two', label: t('reader.book.columns.two') },
              ]}
            />
          )}
          {paged && !canColumns && !phone && <span className="rd-hint">{t('reader.book.columns.narrowHint')}</span>}
          {paged && (
            <Tiles
              label={t('reader.turn.label')}
              value={s.pageTurn}
              onChange={(pageTurn) => set({ pageTurn })}
              options={[
                { value: 'auto', label: t('reader.turn.auto'), icon: ICON.auto },
                { value: 'curl', label: t('reader.turn.curl'), icon: ICON.curl },
                { value: 'slide', label: t('reader.turn.slide'), icon: ICON.slide },
                { value: 'off', label: t('reader.turn.off'), icon: ICON.off },
              ]}
              hint={s.pageTurn === 'auto' ? t('reader.turn.autoHintBook') : undefined}
            />
          )}
          <Seg
            label={t('reader.book.status.label')}
            value={s.statusLine}
            onChange={(statusLine) => set({ statusLine })}
            options={[
              { value: 'page', label: t('reader.book.status.page') },
              { value: 'percent', label: t('reader.book.status.percent') },
              { value: 'time', label: t('reader.book.status.time') },
              { value: 'off', label: t('reader.book.status.off') },
            ]}
          />
          <div className="rd-switches">
            {paged && canGutter && <Switch label={t('reader.gutter')} hint={t('reader.book.phone.edgeNote')} checked={s.gutter} onChange={(gutter) => set({ gutter })} />}
            <Switch label={t('reader.book.justify')} hint={t('reader.book.phone.justifyNote')} checked={s.justify} onChange={(justify) => set({ justify })} />
            <Switch label={t('reader.book.hyphenation')} hint={t('reader.book.phone.hyphenNote')} checked={s.hyphenation} onChange={(hyphenation) => set({ hyphenation })} />
            <Switch
              label={t('reader.book.hints.label')}
              hint={hintNote}
              checked={s.hints && hintsOk}
              disabled={!hintsOk}
              onChange={(hints) => set({ hints })}
            />
          </div>
          {support.target && (
            <Seg
              label={t('reader.book.hints.language')}
              value={translating ? 'translate' : 'explain'}
              onChange={(hintMode) => set({ hintMode })}
              options={[
                { value: 'explain', label: t('reader.book.hints.explain', { language: language(support.lang) }), disabled: support.state === 'missing' || support.state === 'reinstall' },
                { value: 'translate', label: t('reader.book.hints.translate', { language: language(support.target) }), disabled: support.translate !== 'ok' && support.translate !== 'loading' },
              ]}
              hint={t('reader.book.hints.languageNote')}
            />
          )}
          {s.hints && hintsOk && (
            <Slider
              label={t('reader.book.hints.level')}
              value={s.hintLevel}
              min={1}
              max={5}
              onChange={(hintLevel) => set({ hintLevel })}
              format={(v) => t(`reader.book.hints.levels.${v}`)}
              ends={[<span key="a" className="rd-end rd-end-text">{t('reader.book.hints.few')}</span>, <span key="b" className="rd-end rd-end-text">{t('reader.book.hints.many')}</span>]}
            />
          )}
          {phone && api.overridden[api.scope] && (
            <button type="button" className="rd-link" onClick={api.reset}>
              {t(api.scope === 'type' ? 'reader.scope.resetType' : 'reader.scope.reset')}
            </button>
          )}
        </>
      )}
    </div>
  )
}
