import { useTranslation } from 'react-i18next'
import { providerName, relativeTime, type ProviderMatch } from '../../api/metadata'
import { Spinner } from '../busy'
import { LinkIcon, RefreshIcon, SearchIcon } from '../icons'

/**
 * Top of the edit sheet: which providers the entry is matched with and when, plus the two actions that belong to it
 * (identify by hand, refresh from the matched providers).
 */
export function ProviderStrip({ matches, onIdentify, onRefresh, refreshing }: { matches: ProviderMatch[]; onIdentify: () => void; onRefresh: () => void; refreshing: boolean }) {
  const { t } = useTranslation()
  const names = matches.map((m) => providerName(m.provider)).join(', ')
  const when = matches.find((m) => m.matched_at)?.matched_at
  const relative = when ? relativeTime(when) : ''
  return (
    <div className="prov-strip">
      <span className="prov-strip-icon" aria-hidden="true">
        <LinkIcon />
      </span>
      <div className="prov-strip-text">
        <strong title={names || undefined}>{names ? t('metadata.edit.strip.matched', { providers: names }) : t('metadata.edit.strip.none')}</strong>
        {relative && <span className="muted">{t('metadata.edit.strip.last', { relative })}</span>}
      </div>
      <button type="button" className="btn prov-strip-identify" onClick={onIdentify} aria-label={t('metadata.edit.identify')} title={t('metadata.edit.identify')}>
        <SearchIcon />
        <span>{t('metadata.edit.identify')}</span>
      </button>
      <button type="button" className="btn icon prov-strip-refresh" onClick={onRefresh} disabled={refreshing} aria-label={t('metadata.refresh')} title={t('metadata.refresh')}>
        {refreshing ? <Spinner /> : <RefreshIcon />}
        <span>{t('metadata.edit.strip.refresh')}</span>
      </button>
    </div>
  )
}
