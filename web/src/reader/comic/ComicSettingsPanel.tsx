import { useTranslation } from 'react-i18next'
import type { ComicSettings, ReaderType, Scope } from '../settings'
import { Seg, Swatches, Switch } from '../ui'
import type { ReaderSettingsApi } from '../useReaderSettings'

/** Display settings of manga and comics, with the choice where a change applies. */
export function ComicSettingsPanel({ api, type, pdf }: { api: ReaderSettingsApi<ComicSettings>; type: ReaderType; pdf?: boolean }) {
  const { t } = useTranslation()
  const s = api.values
  const set = api.update
  const vertical = s.direction === 'vertical' && !pdf
  const scopes: { value: Scope; label: string }[] = [
    { value: 'type', label: t(`reader.scope.${type}`) },
    ...(api.hasSeries ? [{ value: 'series' as Scope, label: t('reader.scope.series') }] : []),
    { value: 'book', label: t(pdf ? 'reader.scope.bookOnly' : 'reader.scope.book') },
  ]
  return (
    <div className="rd-panel">
      <Seg
        label={t('reader.direction.label')}
        value={s.direction}
        onChange={(direction) => set({ direction })}
        options={[
          { value: 'rtl', label: t('reader.direction.rtl') },
          { value: 'ltr', label: t('reader.direction.ltr') },
          ...(pdf ? [] : [{ value: 'vertical' as const, label: t('reader.direction.vertical') }]),
        ]}
        hint={type === 'manga' && !pdf ? t('reader.direction.hintManga') : undefined}
      />
      {!vertical && (
        <>
          <Seg
            label={t('reader.pages.label')}
            value={s.pages}
            onChange={(pages) => set({ pages })}
            options={[
              { value: 'single', label: t('reader.pages.single') },
              { value: 'double', label: t('reader.pages.double') },
              { value: 'auto', label: t('reader.pages.auto') },
            ]}
          />
          <Seg
            label={t('reader.fit.label')}
            value={s.fit}
            onChange={(fit) => set({ fit })}
            options={[
              { value: 'height', label: t('reader.fit.height') },
              { value: 'width', label: t('reader.fit.width') },
            ]}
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
            hint={s.pageTurn === 'auto' ? t('reader.turn.autoHint') : undefined}
          />
        </>
      )}
      <Swatches
        label={t('reader.background.label')}
        value={s.background}
        onChange={(background) => set({ background })}
        options={[
          { value: 'black', label: t('reader.background.black'), bg: '#0f0f0f', fg: '#e8e4da' },
          { value: 'grey', label: t('reader.background.grey'), bg: '#3a3936', fg: '#ece8de' },
          { value: 'paper', label: t('reader.background.paper'), bg: 'var(--bg)', fg: 'var(--fg)' },
        ]}
      />
      {!vertical && (
        <div className="rd-switches">
          {s.pages !== 'single' && <Switch label={t('reader.coverAlone')} checked={s.coverAlone} onChange={(coverAlone) => set({ coverAlone })} />}
          <Switch label={t('reader.gutter')} checked={s.gutter} onChange={(gutter) => set({ gutter })} />
        </div>
      )}
      {pdf && (
        <div className="rd-switches">
          <Switch label={t('reader.pageNumbers')} checked={s.pageNumbers} onChange={(pageNumbers) => set({ pageNumbers })} />
        </div>
      )}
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
