import { useTranslation } from 'react-i18next'
import { FONTS, type BookSettings, type Paper, type Scope } from '../settings'
import { Seg, Switch } from '../ui'
import type { ReaderSettingsApi } from '../useReaderSettings'
import { FONT_DEFS } from './fonts'
import { FONT_SIZES, paperOf, PAPER_DEFS } from './style'

/** Display settings of reflowable books, with the choice where a change applies. */
export function BookSettingsPanel({ api, ink, canColumns, canGutter }: { api: ReaderSettingsApi<BookSettings>; ink: boolean; canColumns: boolean; canGutter: boolean }) {
  const { t } = useTranslation()
  const s = api.values
  const set = api.update
  const paged = s.view === 'pages'
  const scopes: { value: Scope; label: string }[] = [
    { value: 'type', label: t('reader.scope.books') },
    ...(api.hasSeries ? [{ value: 'series' as Scope, label: t('reader.scope.series') }] : []),
    { value: 'book', label: t('reader.scope.bookOnly') },
  ]
  const papers = Object.keys(PAPER_DEFS) as Exclude<Paper, 'custom'>[]
  const custom = paperOf({ paper: 'custom', customPaper: s.customPaper }, ink)
  return (
    <div className="rd-panel">
      <div className="rd-field" role="group" aria-label={t('reader.book.paper.label')}>
        <span className="rd-label">{t('reader.book.paper.label')}</span>
        <div className="bk-papers">
          {papers.map((p) => {
            const d = paperOf({ paper: p, customPaper: s.customPaper }, ink)
            return (
              <button key={p} type="button" aria-pressed={s.paper === p} title={t(`reader.book.paper.${p}`)} aria-label={t(`reader.book.paper.${p}`)} style={{ background: d.bg, color: d.fg }} onClick={() => set({ paper: p })}>
                Aa
              </button>
            )
          })}
          <label className="bk-custom" data-on={s.paper === 'custom'} style={s.paper === 'custom' ? { background: custom.bg, color: custom.fg } : undefined}>
            <span aria-hidden="true">{s.paper === 'custom' ? 'Aa' : '+'}</span>
            <span className="rd-sr-only">{t('reader.book.paper.custom')}</span>
            <input type="color" value={s.customPaper} aria-label={t('reader.book.paper.custom')} onChange={(e) => set({ paper: 'custom', customPaper: e.target.value })} />
          </label>
        </div>
        <span className="rd-hint">{t(`reader.book.paper.${s.paper}`)}</span>
      </div>

      <div className="rd-field" role="group" aria-label={t('reader.book.font.label')}>
        <span className="rd-label">{t('reader.book.font.label')}</span>
        <div className="bk-fonts">
          {FONTS.map((f) => (
            <button key={f} type="button" aria-pressed={s.font === f} onClick={() => set({ font: f })}>
              <span>{t(`reader.book.font.${f}`)}</span>
              <small>{t(`reader.book.font.kind.${FONT_DEFS[f].kind}`)}</small>
            </button>
          ))}
        </div>
      </div>

      <div className="rd-field" role="group" aria-label={t('reader.book.size')}>
        <span className="rd-label">{t('reader.book.size')}</span>
        <div className="bk-size">
          <button type="button" aria-label={t('reader.book.smaller')} disabled={s.fontSize <= 0} onClick={() => set({ fontSize: s.fontSize - 1 })}>
            <span aria-hidden="true" style={{ fontSize: 14 }}>A</span>
          </button>
          <span className="bk-size-steps" role="img" aria-label={t('reader.book.sizeValue', { px: FONT_SIZES[s.fontSize] })}>
            {FONT_SIZES.map((_, i) => (
              <i key={i} data-on={i <= s.fontSize} />
            ))}
          </span>
          <button type="button" aria-label={t('reader.book.larger')} disabled={s.fontSize >= FONT_SIZES.length - 1} onClick={() => set({ fontSize: s.fontSize + 1 })}>
            <span aria-hidden="true" style={{ fontSize: 22 }}>A</span>
          </button>
        </div>
      </div>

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
      <Seg
        label={t('reader.book.view.label')}
        value={s.view}
        onChange={(view) => set({ view })}
        options={[
          { value: 'pages', label: t('reader.book.view.pages') },
          { value: 'scroll', label: t('reader.book.view.scroll') },
        ]}
      />
      {paged && (
        <>
          <Seg
            label={t('reader.book.columns.label')}
            value={s.columns}
            onChange={(columns) => set({ columns })}
            options={[
              { value: 'auto', label: t('reader.book.columns.auto') },
              { value: 'one', label: t('reader.book.columns.one') },
              { value: 'two', label: t('reader.book.columns.two') },
            ]}
            hint={!canColumns ? t('reader.book.columns.narrowHint') : undefined}
          />
          <Seg
            label={t('reader.turn.label')}
            value={s.pageTurn}
            onChange={(pageTurn) => set({ pageTurn })}
            options={[
              { value: 'auto', label: t('reader.turn.auto') },
              { value: 'curl', label: t('reader.turn.curl') },
              { value: 'slide', label: t('reader.turn.slide') },
              { value: 'off', label: t('reader.turn.off') },
            ]}
            hint={s.pageTurn === 'auto' ? t('reader.turn.autoHintBook') : undefined}
          />
        </>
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
        <Switch label={t('reader.book.justify')} checked={s.justify} onChange={(justify) => set({ justify })} />
        <Switch label={t('reader.book.hyphenation')} checked={s.hyphenation} onChange={(hyphenation) => set({ hyphenation })} />
        {paged && canGutter && <Switch label={t('reader.gutter')} checked={s.gutter} onChange={(gutter) => set({ gutter })} />}
      </div>
      <div className="rd-scope">
        <Seg label={t('reader.scope.label')} value={api.scope} onChange={api.setScope} options={scopes} />
        {api.overridden[api.scope] && (
          <button type="button" className="rd-link" onClick={api.reset}>
            {t(api.scope === 'type' ? 'reader.scope.resetType' : 'reader.scope.reset')}
          </button>
        )}
      </div>
    </div>
  )
}
