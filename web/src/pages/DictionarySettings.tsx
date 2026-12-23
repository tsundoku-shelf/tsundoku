import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api } from '../api/client'
import { dictionaryUsable, type DictionaryList, type DictionaryStatus } from '../api/dictionary'
import { ConfirmButton } from '../components/ConfirmButton'
import { formatSize } from '../api/requests'
import { errorText } from '../lib/errors'
import { LoadError } from '../components/LoadError'

const key = ['dictionaries']

/** Admin page: install, cancel and remove the offline dictionaries of the reader. */
export default function DictionarySettings() {
  const { t } = useTranslation()
  const list = useQuery({
    queryKey: key,
    queryFn: () => api<DictionaryList>('GET', '/dictionaries'),
    refetchInterval: (q) => (q.state.data?.dictionaries.some((d) => d.state === 'installing') ? 1000 : false),
  })
  return (
    <div className="admin-page">
      <div className="page-head">
        <div className="page-head-text">
          <h1 className="page-title">{t('dictionary.title')}</h1>
          <span className="page-meta">{t('dictionary.intro')}</span>
        </div>
      </div>
      {list.isError && <LoadError onRetry={() => void list.refetch()} />}
      {list.data && (
        <section className="card" aria-labelledby="dict-langs">
          <div className="card-head">
            <h2 id="dict-langs">{t('dictionary.languages')}</h2>
          </div>
          <AutoUpdate on={list.data.auto_update} />
          <div>
            {list.data.dictionaries.map((d) => (
              <Language key={d.lang} d={d} autoUpdate={list.data.auto_update} />
            ))}
          </div>
          <p className="prov-note">{t('dictionary.translationsNote')}</p>
          <p className="prov-note">{t('dictionary.licence')}</p>
        </section>
      )}
    </div>
  )
}

/** The switch for reinstalling outdated dictionaries in the background. */
function AutoUpdate({ on }: { on: boolean }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const set = useMutation({
    mutationFn: (v: boolean) => api('PUT', '/dictionaries/settings', { auto_update: v }),
    onSettled: () => qc.invalidateQueries({ queryKey: key }),
  })
  return (
    <div className="row dict-auto">
      <div className="row-text">
        <span className="row-title" id="dict-auto-label">
          {t('dictionary.autoUpdate')}
        </span>
        <span className="row-hint" id="dict-auto-hint">
          {t('dictionary.autoUpdateHint')}
        </span>
        {set.error && (
          <span className="error" role="alert">
            {errorText(t, set.error)}
          </span>
        )}
      </div>
      <div className="row-actions">
        <button
          type="button"
          className="switch"
          role="switch"
          aria-checked={on}
          aria-labelledby="dict-auto-label"
          aria-describedby="dict-auto-hint"
          disabled={set.isPending}
          onClick={() => set.mutate(!on)}
        />
      </div>
    </div>
  )
}

function Language({ d, autoUpdate }: { d: DictionaryStatus; autoUpdate: boolean }) {
  const { t, i18n } = useTranslation()
  const qc = useQueryClient()
  const done = { onSettled: () => qc.invalidateQueries({ queryKey: key }) }
  const install = useMutation({ mutationFn: () => api('POST', `/dictionaries/${d.lang}/install`), ...done })
  const cancel = useMutation({ mutationFn: () => api('POST', `/dictionaries/${d.lang}/cancel`), ...done })
  const remove = useMutation({ mutationFn: () => api('DELETE', `/dictionaries/${d.lang}`), ...done })
  const fmt = new Intl.NumberFormat(i18n.language)
  const err = install.error ?? cancel.error ?? remove.error
  const pct = d.bytes_total ? Math.min(100, Math.round(((d.bytes_read ?? 0) / d.bytes_total) * 100)) : null
  const name = t(`dictionary.lang.${d.lang}`, { defaultValue: d.name })

  return (
    <div className="row dict-row">
      <div className="row-text">
        <span className="row-title">
          {name} <span className={`chip dict-state ${d.state}`}>{t(`dictionary.state.${d.state}`)}</span>
        </span>
        {d.state === 'installed' && (
          <span className="row-hint">
            {t('dictionary.facts', {
              entries: fmt.format(d.entries),
              size: formatSize(d.size_bytes ?? 0, i18n.language),
            })}
            {d.installed_at && ` · ${t('dictionary.installedOn', { date: new Date(d.installed_at).toLocaleDateString(i18n.language) })}`}
          </span>
        )}
        {d.state === 'installed' && d.update_needed && <span className="row-hint">{t(autoUpdate ? 'dictionary.updateSoon' : 'dictionary.updateNeeded')}</span>}
        {d.state === 'not_installed' && <span className="row-hint">{t('dictionary.notInstalledHint')}</span>}
        {d.state === 'installing' && (
          <>
            <span
              className={`dict-bar${pct === null ? ' indeterminate' : ''}`}
              role="progressbar"
              aria-label={t('dictionary.progress', { name })}
              aria-valuemin={0}
              aria-valuemax={100}
              aria-valuenow={pct ?? undefined}
            >
              <i style={pct === null ? undefined : { width: `${pct}%` }} />
            </span>
            {d.automatic && <span className="row-hint">{t('dictionary.updatingAuto')}</span>}
            {!d.automatic && dictionaryUsable(d) && <span className="row-hint">{t('dictionary.updatingUsable')}</span>}
            <span className="row-hint" role="status">
              {d.step ? t(`dictionary.steps.${d.step}`) : t('dictionary.working')}
              {pct !== null && d.step !== 'hints' && ` ${t('dictionary.downloading', { percent: pct, read: formatSize(d.bytes_read ?? 0, i18n.language), total: formatSize(d.bytes_total ?? 0, i18n.language) })}`}
              {(d.step === undefined || d.step === 'dictionary') && ` · ${t('dictionary.importing', { entries: fmt.format(d.entries) })}`}
            </span>
          </>
        )}
        {d.state === 'failed' && (
          <span className="error" role="alert">
            {t('dictionary.failed', { error: d.error })}
          </span>
        )}
        <span className="row-hint dict-source">
          {t('dictionary.source')}: <span className="dict-url">{d.source}</span> · {d.license}
        </span>
        {d.freq_source && (
          <span className="row-hint dict-source">
            {t('dictionary.freqSource')}: <span className="dict-url">{d.freq_source}</span> · wordfreq, CC BY-SA 4.0
          </span>
        )}
        {err && (
          <span className="error" role="alert">
            {errorText(t, err)}
          </span>
        )}
      </div>
      <div className="row-actions">
        {d.state === 'installing' ? (
          <button type="button" className="btn" disabled={cancel.isPending} onClick={() => cancel.mutate()}>
            {t('dictionary.cancel')}
          </button>
        ) : (
          <>
            <button type="button" className="btn primary" disabled={install.isPending} onClick={() => install.mutate()}>
              {t(d.state === 'installed' ? 'dictionary.update' : d.state === 'failed' ? 'dictionary.retry' : 'dictionary.install')}
            </button>
            {(d.state === 'installed' || d.state === 'failed') && (
              <ConfirmButton label={t('dictionary.remove')} question={t('dictionary.removeQuestion', { name })} disabled={remove.isPending} onConfirm={() => remove.mutate()} />
            )}
          </>
        )}
      </div>
    </div>
  )
}
