import { useMutation, useQuery, useQueryClient, type UseMutationResult } from '@tanstack/react-query'
import { motion, Reorder, useDragControls } from 'motion/react'
import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '../api/client'
import type { Library, MediaKind } from '../api/libraries'
import type { CredentialField, MetadataJobs, MetadataProvider, MetadataSettings as MetadataOptions, SettingField } from '../api/metadata'
import { Select } from '../components/Select'
import { Sheet } from '../components/Sheet'
import { settingOptions } from '../components/stores'
import { LibraryWriteback } from '../components/LibraryWriteback'
import { MetadataRefresh } from '../components/MetadataRefresh'
import { ReviewLink } from '../components/ReviewLink'
import { errorText } from '../lib/errors'
import { segStyle } from '../components/seg'
import { LoadError } from '../components/LoadError'

const KINDS: MediaKind[] = ['book', 'manga', 'comic']
const providersKey = ['metadata', 'providers']

type Update = { enabled?: boolean; credentials?: string; settings?: Record<string, unknown> }

/** Admin page: which metadata providers are used, with which key, and in which order. */
export default function MetadataSettings() {
  const { t } = useTranslation()
  const providers = useQuery({ queryKey: providersKey, queryFn: () => api<MetadataProvider[]>('GET', '/metadata/providers') })
  const libs = useQuery({ queryKey: ['libraries'], queryFn: () => api<Library[]>('GET', '/libraries') })
  const [kind, setKind] = useState<MediaKind>('book')

  return (
    <div className="admin-page wide">
      <div className="page-head">
        <div className="page-head-text">
          <h1 className="page-title">{t('metadata.title')}</h1>
          <span className="page-meta">{t('metadata.intro')}</span>
        </div>
      </div>
      <Jobs />
      <PlotSetting />
      {providers.isError && <LoadError onRetry={() => void providers.refetch()} />}
      <div className={`meta-cards${providers.data && libs.data && libs.data.length > 0 ? ' two' : ''}`}>
      {providers.data && (
        <section className="card" aria-labelledby="meta-providers">
          <div className="card-head split">
            <div>
              <h2 id="meta-providers">{t('metadata.providersHeading')}</h2>
              <p>{t('metadata.orderHint')}</p>
            </div>
            <div className="seg" style={segStyle(KINDS.length, KINDS.indexOf(kind))} role="group" aria-label={t('metadata.mediaType')}>
              {KINDS.map((k) => (
                <button key={k} type="button" aria-pressed={kind === k} onClick={() => setKind(k)}>
                  {t(`kinds.${k}`)}
                </button>
              ))}
            </div>
          </div>
          <KindGroup key={kind} kind={kind} providers={providers.data.filter((p) => p.media_types.includes(kind))} />
        </section>
      )}
      {libs.data && libs.data.length > 0 && (
        <section className="card" aria-labelledby="meta-libraries">
          <div className="card-head">
            <h2 id="meta-libraries">{t('metadata.libraries')}</h2>
            <p>{t('metadata.librariesHint')}</p>
          </div>
          {libs.data.map((l) => (
            <div key={l.id} className="row lib">
              <div className="row-text">
                <span className="row-title">
                  {l.name}
                  <span className="chip accent">{t(`kinds.${l.kind}`)}</span>
                </span>
              </div>
              <div className="row-actions">
                <ReviewLink libraryId={l.id} always />
                <MetadataRefresh libraryId={l.id} />
              </div>
              <LibraryWriteback library={l} />
            </div>
          ))}
        </section>
      )}
      </div>
    </div>
  )
}

/** Instance-wide option: plot summaries win over blurbs. Saved at once. */
function PlotSetting() {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const key = ['metadata', 'settings']
  const settings = useQuery({ queryKey: key, queryFn: () => api<MetadataOptions>('GET', '/metadata/settings') })
  const save = useMutation({
    mutationFn: (v: boolean) => api<MetadataOptions>('PUT', '/metadata/settings', { prefer_plot_summaries: v }),
    onSuccess: (data) => qc.setQueryData(key, data),
  })
  if (settings.isError) return <LoadError onRetry={() => void settings.refetch()} />
  if (!settings.data) return null
  const on = settings.data.prefer_plot_summaries
  return (
    <section className="card" aria-labelledby="meta-plot">
      <div className="row">
        <div className="row-text">
          <span className="row-title" id="meta-plot">
            {t('metadata.plot.label')}
          </span>
          <span className="row-hint" id="meta-plot-hint">
            {t('metadata.plot.hint')}
          </span>
        </div>
        <div className="row-actions">
          <button
            type="button"
            className="switch"
            role="switch"
            aria-checked={on}
            aria-labelledby="meta-plot"
            aria-describedby="meta-plot-hint"
            disabled={save.isPending}
            onClick={() => save.mutate(!on)}
          />
        </div>
      </div>
      {save.isError && <p className="error small">{errorText(t, save.error)}</p>}
    </section>
  )
}

/** Counts of the background queue; refreshed while the page is open. */
function Jobs() {
  const { t } = useTranslation()
  const jobs = useQuery({ queryKey: ['metadata', 'jobs'], queryFn: () => api<MetadataJobs>('GET', '/metadata/jobs'), refetchInterval: 5000 })
  const q = jobs.data?.queue
  return (
    <section className="job-bar" aria-labelledby="meta-jobs">
      <span>
        <strong id="meta-jobs">{t('metadata.jobs')}</strong>
        {jobs.data && (
          <span role="status">
            {' · '}
            {jobs.data.idle ? t('metadata.idle') : t('metadata.busy')}
          </span>
        )}
      </span>
      {jobs.isError && <span className="error">{t('errors.network')}</span>}
      <dl className="job-stats">
        {(['queued', 'delayed', 'running', 'failed'] as const).map((k) => (
          <div key={k} className={k === 'failed' && q && q.failed > 0 ? 'chip warn' : 'chip'}>
            <dt>{t(`metadata.${k}`)}</dt>
            <dd>{q ? q[k] : '–'}</dd>
          </div>
        ))}
      </dl>
      {q && q.writeback > 0 && (
        <p className="job-note" role="status">
          {t('metadata.writePending', { count: q.writeback })}
        </p>
      )}
    </section>
  )
}

/** The providers of one media type in the order they are asked; drag the handle or use the buttons. */
function KindGroup({ kind, providers }: { kind: MediaKind; providers: MetadataProvider[] }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const serverOrder = [...providers].sort((a, b) => (a.priority[kind] ?? 0) - (b.priority[kind] ?? 0)).map((p) => p.id)
  const serverKey = serverOrder.join(',')
  // The order shown while dragging and until the server has confirmed it; a new server order replaces it.
  const [local, setLocal] = useState<{ base: string; ids: string[] } | null>(null)
  const order = local && local.base === serverKey ? local.ids : serverOrder
  const setOrder = (ids: string[]) => setLocal({ base: serverKey, ids })

  const save = useMutation({
    mutationFn: (ids: string[]) => api('PUT', `/metadata/priority/${kind}`, { providers: ids }),
    onError: () => setLocal(null),
    onSettled: () => qc.invalidateQueries({ queryKey: providersKey }),
  })
  const commit = (ids: string[]) => {
    if (ids.join(',') !== serverKey) save.mutate(ids)
  }
  const move = (from: number, to: number) => {
    if (to < 0 || to >= order.length) return
    const next = [...order]
    next.splice(to, 0, next.splice(from, 1)[0])
    setOrder(next)
    commit(next)
  }
  const byId = new Map(providers.map((p) => [p.id, p]))

  return (
    <>
      {providers.length === 0 && <p className="muted prov-empty">{t('metadata.noProviders')}</p>}
      {save.isError && <p className="error">{errorText(t, save.error)}</p>}
      <Reorder.Group as="ol" axis="y" values={order} onReorder={setOrder} className="prov-list">
        {order.map((id, i) => {
          const p = byId.get(id)
          return p && <ProviderRow key={id} provider={p} index={i} count={order.length} move={move} onDrop={() => commit(order)} />
        })}
      </Reorder.Group>
    </>
  )
}

function ProviderRow(props: { provider: MetadataProvider; index: number; count: number; move: (from: number, to: number) => void; onDrop: () => void }) {
  const { provider: p, index, count, move, onDrop } = props
  const { t } = useTranslation()
  const qc = useQueryClient()
  const controls = useDragControls()
  const [keyOpen, setKeyOpen] = useState(false)
  const [setOpen, setSetOpen] = useState(false)
  const update = useMutation({
    mutationFn: (body: Update) => api<MetadataProvider>('PUT', `/metadata/providers/${p.id}`, body),
    onSuccess: () => qc.invalidateQueries({ queryKey: providersKey }),
  })
  const canEnable = !p.requires_credentials || p.credentials_set
  const hasKey = p.requires_credentials || p.key_url !== ''
  const multi = p.credential_fields.length > 1
  // Providers with several fields (username and password) speak of credentials, not of a key.
  const w = (key: string) => t(`metadata.${key}${multi ? 'Multi' : ''}`)

  return (
    <Reorder.Item
      as="li"
      value={p.id}
      dragListener={false}
      dragControls={controls}
      onDragEnd={onDrop}
      className={p.enabled ? 'row prov' : 'row prov off'}
      whileDrag={{ scale: 1.01, boxShadow: '0 10px 28px rgb(0 0 0 / 0.22)', zIndex: 5 }}
      transition={{ type: 'spring', stiffness: 400, damping: 34 }}
    >
      <button type="button" className="grip" aria-label={t('metadata.drag', { name: p.name })} onPointerDown={(e) => controls.start(e)}>
        <span className="rank" aria-label={t('metadata.position', { n: index + 1 })}>
          {index + 1}
        </span>
        <svg width="16" height="16" viewBox="0 0 24 24" fill="currentColor" aria-hidden="true">
          <circle cx="9" cy="6" r="1.7" />
          <circle cx="15" cy="6" r="1.7" />
          <circle cx="9" cy="12" r="1.7" />
          <circle cx="15" cy="12" r="1.7" />
          <circle cx="9" cy="18" r="1.7" />
          <circle cx="15" cy="18" r="1.7" />
        </svg>
      </button>
      <div className="row-text">
        <span className="row-title">
          <span className="prov-name">{p.name}</span>
          {p.paid && <span className="chip warn">{t('metadata.paid')}</span>}
          {p.scraper && <span className="chip">{t('metadata.scraperBadge')}</span>}
          {p.credentials_set && <span className="chip accent">{w('keySet')}</span>}
          {!p.credentials_set && p.requires_credentials && <span className="chip warn">{w('keyMissing')}</span>}
          {p.setting_fields.length > 0 && (
            <button type="button" className="chip prov-setting-chip" aria-haspopup="dialog" aria-label={t('metadata.settingsFor', { name: p.name })} onClick={() => setSetOpen(true)}>
              <SettingValue provider={p} />
            </button>
          )}
        </span>
        <span className="row-hint">{t(`metadata.provider.${p.id}`, { defaultValue: p.description })}</span>
        {p.scraper && (
          <span className="prov-warn">
            <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
              <circle cx="12" cy="12" r="9" />
              <path d="M3 12h18M12 3c2.5 2.6 3.8 5.6 3.8 9s-1.3 6.4-3.8 9c-2.5-2.6-3.8-5.6-3.8-9S9.5 5.6 12 3z" />
            </svg>
            <span>{t('metadata.scraperNote')}</span>
          </span>
        )}
        {hasKey && (p.key_url || p.paid) && (
          <span className="prov-links">
            {p.key_url && (
              <a href={p.key_url} target="_blank" rel="noreferrer noopener">
                {w('getKey')}
              </a>
            )}
            {p.paid && <span className="muted">{t('metadata.paidNote')}</span>}
          </span>
        )}
      </div>
      <div className="prov-ctl">
        {hasKey && (
          <button type="button" className="btn" aria-expanded={keyOpen} onClick={() => setKeyOpen(!keyOpen)}>
            <svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
              <path d="M8 11a4 4 0 1 0 0 8 4 4 0 1 0 0-8zM10.8 12.2 20 3M16 7l3 3M14 9l2 2" />
            </svg>
            {keyOpen ? t('metadata.closeKey') : p.credentials_set ? w('changeKey') : w('setKey')}
          </button>
        )}
        {p.setting_fields.length > 0 && (
          <button type="button" className="btn icon sm" aria-haspopup="dialog" aria-label={t('metadata.settingsFor', { name: p.name })} onClick={() => setSetOpen(true)}>
            <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
              <circle cx="12" cy="12" r="3" />
              <path d="M19.4 15a1.7 1.7 0 0 0 .3 1.8l.1.1a2 2 0 1 1-2.8 2.8l-.1-.1a1.7 1.7 0 0 0-1.8-.3 1.7 1.7 0 0 0-1 1.5V21a2 2 0 1 1-4 0v-.1a1.7 1.7 0 0 0-1.1-1.5 1.7 1.7 0 0 0-1.8.3l-.1.1a2 2 0 1 1-2.8-2.8l.1-.1a1.7 1.7 0 0 0 .3-1.8 1.7 1.7 0 0 0-1.5-1H3a2 2 0 1 1 0-4h.1a1.7 1.7 0 0 0 1.5-1.1 1.7 1.7 0 0 0-.3-1.8l-.1-.1a2 2 0 1 1 2.8-2.8l.1.1a1.7 1.7 0 0 0 1.8.3H9a1.7 1.7 0 0 0 1-1.5V3a2 2 0 1 1 4 0v.1a1.7 1.7 0 0 0 1 1.5 1.7 1.7 0 0 0 1.8-.3l.1-.1a2 2 0 1 1 2.8 2.8l-.1.1a1.7 1.7 0 0 0-.3 1.8V9a1.7 1.7 0 0 0 1.5 1H21a2 2 0 1 1 0 4h-.1a1.7 1.7 0 0 0-1.5 1z" />
            </svg>
          </button>
        )}
        <button type="button" className="btn icon sm" disabled={index === 0} aria-label={t('metadata.moveUp', { name: p.name })} onClick={() => move(index, index - 1)}>
          <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
            <path d="m6 15 6-6 6 6" />
          </svg>
        </button>
        <button type="button" className="btn icon sm" disabled={index === count - 1} aria-label={t('metadata.moveDown', { name: p.name })} onClick={() => move(index, index + 1)}>
          <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
            <path d="m6 9 6 6 6-6" />
          </svg>
        </button>
        <button
          type="button"
          className="switch"
          role="switch"
          aria-checked={p.enabled}
          aria-label={t('metadata.use', { name: p.name })}
          title={canEnable ? undefined : w('needsKeyFirst')}
          disabled={update.isPending || (!p.enabled && !canEnable)}
          onClick={() => update.mutate({ enabled: !p.enabled })}
        />
      </div>
      {(update.isError && !keyOpen) || (keyOpen && hasKey) ? (
        <div className="prov-extra">
          {update.isError && !keyOpen && <p className="error small">{errorText(t, update.error)}</p>}
          {keyOpen && hasKey && <KeyForm provider={p} update={update} onDone={() => setKeyOpen(false)} />}
        </div>
      ) : null}
      {p.setting_fields.length > 0 && (
        <Sheet
          open={setOpen}
          title={p.name}
          subtitle={t('metadata.settingsTitle')}
          onClose={() => setSetOpen(false)}
          className="prov-sheet"
          footer={
            <button type="button" className="btn primary" onClick={() => setSetOpen(false)}>
              {t('metadata.done')}
            </button>
          }
        >
          {update.isError && <p className="error small">{errorText(t, update.error)}</p>}
          {p.setting_fields.map((f) => (
            <SettingSelect key={f.name} provider={p} field={f} update={update} />
          ))}
        </Sheet>
      )}
    </Reorder.Item>
  )
}

/** The current settings of a provider in a few characters: flag and raw value ("amazon.de", "de/de"). */
function SettingValue({ provider: p }: { provider: MetadataProvider }) {
  const { t, i18n } = useTranslation()
  return (
    <>
      {p.setting_fields.map((f) => {
        const stored = p.settings[f.name]
        const value = typeof stored === 'string' && f.options.some((o) => o.value === stored) ? stored : f.default
        const opt = settingOptions(f, i18n.language, t).find((o) => o.value === value)
        return (
          <span key={f.name} className="prov-setting-val">
            {opt?.icon}
            {value || opt?.label}
          </span>
        )
      })}
    </>
  )
}

/** A select for an option the provider declares; a change is saved at once, keeping the other settings. */
function SettingSelect(props: { provider: MetadataProvider; field: SettingField; update: UseMutationResult<MetadataProvider, Error, Update> }) {
  const { provider: p, field: f, update } = props
  const { t, i18n } = useTranslation()
  const stored = p.settings[f.name]
  const value = typeof stored === 'string' && f.options.some((o) => o.value === stored) ? stored : f.default
  const id = `setting-${p.id}-${f.name}`
  const hint = t(`metadata.setting.${f.name}Hint`, { defaultValue: '' })
  return (
    <div className="prov-setting">
      <span id={`${id}-label`}>{t(`metadata.setting.${f.name}`, { defaultValue: f.name })}</span>
      <Select
        id={id}
        size="form"
        value={value}
        disabled={update.isPending}
        aria-labelledby={`${id}-label`}
        aria-describedby={hint ? `${id}-hint` : undefined}
        onChange={(v) => update.mutate({ settings: { ...p.settings, [f.name]: v } })}
        options={settingOptions(f, i18n.language, t)}
      />
      <small id={`${id}-hint`} className="muted">
        {hint}
      </small>
    </div>
  )
}

/**
 * Write-only: stored credentials are never shown, new ones replace them. A provider with one field gets its
 * value as the credentials; with several (Metron) they are sent as a JSON object keyed by field name.
 */
function KeyForm(props: { provider: MetadataProvider; update: UseMutationResult<MetadataProvider, Error, Update>; onDone: () => void }) {
  const { provider: p, update, onDone } = props
  const { t } = useTranslation()
  const fields = p.credential_fields
  const multi = fields.length > 1
  const [values, setValues] = useState<Record<string, string>>({})
  const filled = fields.every((f) => (values[f.name] ?? '').trim() !== '')
  // Credentials that a provider cannot do without also switch it on the first time.
  const switchOn = p.requires_credentials && !p.enabled
  const credentials = () => {
    if (!multi) return (values[fields[0].name] ?? '').trim()
    return JSON.stringify(Object.fromEntries(fields.map((f) => [f.name, (values[f.name] ?? '').trim()])))
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!filled) return
    update.mutate({ credentials: credentials(), ...(switchOn ? { enabled: true } : {}) }, { onSuccess: () => { setValues({}); onDone() } })
  }
  const remove = () => {
    if (!window.confirm(t(multi ? 'metadata.removeKeyConfirmMulti' : 'metadata.removeKeyConfirm', { name: p.name }))) return
    update.mutate({ credentials: '', ...(p.requires_credentials ? { enabled: false } : {}) }, { onSuccess: onDone })
  }
  const hint = p.credentials_set ? 'keyHintSet' : p.requires_credentials ? 'keyHintRequired' : 'keyHintOptional'
  return (
    <motion.form className="key-form" onSubmit={submit} initial={{ opacity: 0, height: 0 }} animate={{ opacity: 1, height: 'auto' }} transition={{ duration: 0.2 }}>
      {fields.map((f, i) => (
        <CredentialInput
          key={f.name}
          field={f}
          value={values[f.name] ?? ''}
          set={p.credentials_set}
          hint={i === fields.length - 1 ? t(multi ? `metadata.${hint}Multi` : `metadata.${hint}`) : undefined}
          onChange={(v) => setValues({ ...values, [f.name]: v })}
        />
      ))}
      {update.isError && <p className="error">{errorText(t, update.error)}</p>}
      <div className="buttons">
        {p.credentials_set && (
          <button type="button" className="btn danger" disabled={update.isPending} onClick={remove}>
            {t(multi ? 'metadata.removeKeyMulti' : 'metadata.removeKey')}
          </button>
        )}
        <button className="btn primary" disabled={update.isPending || !filled}>
          {switchOn ? t('metadata.saveKeyEnable') : t(multi ? 'metadata.saveKeyMulti' : 'metadata.saveKey')}
        </button>
      </div>
    </motion.form>
  )
}

function CredentialInput(props: { field: CredentialField; value: string; set: boolean; hint?: string; onChange: (v: string) => void }) {
  const { field: f, value, set, hint, onChange } = props
  const { t } = useTranslation()
  return (
    <label>
      {t(`metadata.field.${f.label}`, { defaultValue: f.name })}
      <input
        type={f.secret ? 'password' : 'text'}
        name={`metadata-${f.name}`}
        autoComplete={f.secret ? 'new-password' : 'off'}
        autoCapitalize="none"
        spellCheck={false}
        data-1p-ignore
        value={value}
        placeholder={set ? '••••••••••••' : ''}
        onChange={(e) => onChange(e.target.value)}
      />
      {hint && <small className="muted">{hint}</small>}
    </label>
  )
}
