import { useMutation, useQuery, useQueryClient, type UseMutationResult } from '@tanstack/react-query'
import { motion, Reorder, useDragControls } from 'motion/react'
import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { api, type CredentialField, type Library, type MediaKind, type MetadataJobs, type MetadataProvider, type SettingField } from '../api'
import { LibraryWriteback } from '../components/LibraryWriteback'
import { MetadataRefresh } from '../components/MetadataRefresh'
import { ReviewLink } from '../components/ReviewLink'
import { errorText } from './errors'

const KINDS: MediaKind[] = ['book', 'manga', 'comic']
const providersKey = ['metadata', 'providers']

type Update = { enabled?: boolean; credentials?: string; settings?: Record<string, unknown> }

/** Admin page: which metadata providers are used, with which key, and in which order. */
export default function MetadataSettings() {
  const { t } = useTranslation()
  const providers = useQuery({ queryKey: providersKey, queryFn: () => api<MetadataProvider[]>('GET', '/metadata/providers') })
  const libs = useQuery({ queryKey: ['libraries'], queryFn: () => api<Library[]>('GET', '/libraries') })

  return (
    <>
      <div className="title-row">
        <h1>{t('metadata.title')}</h1>
      </div>
      <p className="muted">{t('metadata.intro')}</p>
      <Jobs />
      {providers.isError && <p className="error">{t('errors.network')}</p>}
      {providers.data &&
        KINDS.map((kind, i) => (
          <motion.section
            key={kind}
            aria-labelledby={`meta-${kind}`}
            initial={{ opacity: 0, y: 12 }}
            animate={{ opacity: 1, y: 0 }}
            transition={{ duration: 0.3, delay: 0.05 + i * 0.07 }}
          >
            <KindGroup kind={kind} providers={providers.data.filter((p) => p.media_types.includes(kind))} />
          </motion.section>
        ))}
      {libs.data && libs.data.length > 0 && (
        <section className="card" aria-labelledby="meta-libraries">
          <h2 id="meta-libraries">{t('metadata.libraries')}</h2>
          <p className="muted small">{t('metadata.librariesHint')}</p>
          <ul className="list">
            {libs.data.map((l) => (
              <li key={l.id} className="lib-row">
                <span>
                  <strong>{l.name}</strong>
                  <span className="badge">{t(`kinds.${l.kind}`)}</span>
                </span>
                <span className="lib-actions">
                  <ReviewLink libraryId={l.id} always />
                  <MetadataRefresh libraryId={l.id} />
                </span>
                <LibraryWriteback library={l} />
              </li>
            ))}
          </ul>
        </section>
      )}
    </>
  )
}

/** Counts of the background queue; refreshed while the page is open. */
function Jobs() {
  const { t } = useTranslation()
  const jobs = useQuery({ queryKey: ['metadata', 'jobs'], queryFn: () => api<MetadataJobs>('GET', '/metadata/jobs'), refetchInterval: 5000 })
  const q = jobs.data?.queue
  return (
    <section className="card" aria-labelledby="meta-jobs">
      <div className="card-head">
        <h2 id="meta-jobs">{t('metadata.jobs')}</h2>
        {jobs.data && (
          <span className="small muted" role="status">
            {jobs.data.idle ? t('metadata.idle') : t('metadata.busy')}
          </span>
        )}
      </div>
      {jobs.isError && <p className="error">{t('errors.network')}</p>}
      <dl className="stats">
        {(['queued', 'delayed', 'running', 'failed'] as const).map((k) => (
          <div key={k} className={k === 'failed' && q && q.failed > 0 ? 'stat stat-bad' : 'stat'}>
            <dd>{q ? q[k] : '–'}</dd>
            <dt>{t(`metadata.${k}`)}</dt>
          </div>
        ))}
      </dl>
      {q && q.writeback > 0 && (
        <p className="small muted" role="status">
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
      <div className="section-head">
        <h2 id={`meta-${kind}`} className="label">
          {t(`kinds.${kind}`)}
        </h2>
        {providers.length > 1 && <span className="small muted">{t('metadata.orderHint')}</span>}
      </div>
      {providers.length === 0 && <p className="muted">{t('metadata.noProviders')}</p>}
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
  const update = useMutation({
    mutationFn: (body: Update) => api<MetadataProvider>('PUT', `/metadata/providers/${p.id}`, body),
    onSuccess: () => qc.invalidateQueries({ queryKey: providersKey }),
  })
  const canEnable = !p.requires_credentials || p.credentials_set
  const hasKey = p.requires_credentials || p.key_url !== ''
  const multi = p.credential_fields.length > 1
  // Providers with several fields (username and password) speak of credentials, not of a key.
  const w = (key: string) => t(`metadata.${key}${multi ? 'Multi' : ''}`)
  const keyStatus = p.credentials_set ? 'keySet' : p.requires_credentials ? 'keyMissing' : hasKey ? 'keyOptional' : 'keyNone'

  return (
    <Reorder.Item
      as="li"
      value={p.id}
      dragListener={false}
      dragControls={controls}
      onDragEnd={onDrop}
      className={p.enabled ? 'prov' : 'prov off'}
      whileDrag={{ scale: 1.015, boxShadow: '0 10px 28px rgb(0 0 0 / 0.22)', zIndex: 5 }}
      transition={{ type: 'spring', stiffness: 400, damping: 34 }}
    >
      <div className="prov-main">
        <button
          type="button"
          className="icon-btn grip"
          aria-label={t('metadata.drag', { name: p.name })}
          onPointerDown={(e) => controls.start(e)}
        >
          <svg viewBox="0 0 24 24" aria-hidden="true">
            <path d="M9 6h.01M15 6h.01M9 12h.01M15 12h.01M9 18h.01M15 18h.01" />
          </svg>
        </button>
        <span className="prov-pos" aria-label={t('metadata.position', { n: index + 1 })}>
          {index + 1}
        </span>
        <div className="prov-text">
          <h3>
            {p.name}
            {p.paid && <span className="badge">{t('metadata.paid')}</span>}
            {p.scraper && <span className="badge">{t('metadata.scraperBadge')}</span>}
          </h3>
          <p className="muted small">{t(`metadata.provider.${p.id}`, { defaultValue: p.description })}</p>
          {p.scraper && <p className="small prov-warn">{t('metadata.scraperNote')}</p>}
          <p className={`small prov-key ${keyStatus}`}>{w(keyStatus)}</p>
        </div>
        <div className="prov-ctl">
          <div className="moves">
            <button type="button" className="icon-btn" disabled={index === 0} aria-label={t('metadata.moveUp', { name: p.name })} onClick={() => move(index, index - 1)}>
              <svg viewBox="0 0 24 24" aria-hidden="true">
                <path d="m6 15 6-6 6 6" />
              </svg>
            </button>
            <button
              type="button"
              className="icon-btn"
              disabled={index === count - 1}
              aria-label={t('metadata.moveDown', { name: p.name })}
              onClick={() => move(index, index + 1)}
            >
              <svg viewBox="0 0 24 24" aria-hidden="true">
                <path d="m6 9 6 6 6-6" />
              </svg>
            </button>
          </div>
          <label className="switch" title={canEnable ? undefined : w('needsKeyFirst')}>
            <input
              type="checkbox"
              role="switch"
              checked={p.enabled}
              disabled={update.isPending || (!p.enabled && !canEnable)}
              aria-label={t('metadata.use', { name: p.name })}
              onChange={(e) => update.mutate({ enabled: e.target.checked })}
            />
            <span className="slider" aria-hidden="true" />
          </label>
        </div>
      </div>
      {update.isError && !keyOpen && <p className="error small">{errorText(t, update.error)}</p>}
      {p.setting_fields.length > 0 && (
        <div className="prov-settings">
          {p.setting_fields.map((f) => (
            <SettingSelect key={f.name} provider={p} field={f} update={update} />
          ))}
        </div>
      )}
      {hasKey && (
        <div className="prov-keys">
          <button type="button" aria-expanded={keyOpen} onClick={() => setKeyOpen(!keyOpen)}>
            {keyOpen ? t('metadata.closeKey') : p.credentials_set ? w('changeKey') : w('setKey')}
          </button>
          {p.key_url && (
            <a href={p.key_url} target="_blank" rel="noreferrer noopener" className="small">
              {w('getKey')}
            </a>
          )}
          {p.paid && <span className="small muted">{t('metadata.paidNote')}</span>}
        </div>
      )}
      {keyOpen && hasKey && <KeyForm provider={p} update={update} onDone={() => setKeyOpen(false)} />}
    </Reorder.Item>
  )
}

/** A select for an option the provider declares; a change is saved at once, keeping the other settings. */
function SettingSelect(props: { provider: MetadataProvider; field: SettingField; update: UseMutationResult<MetadataProvider, Error, Update> }) {
  const { provider: p, field: f, update } = props
  const { t } = useTranslation()
  const stored = p.settings[f.name]
  const value = typeof stored === 'string' && f.options.some((o) => o.value === stored) ? stored : f.default
  const id = `setting-${p.id}-${f.name}`
  return (
    <label htmlFor={id} className="prov-setting">
      <span>{t(`metadata.setting.${f.name}`, { defaultValue: f.name })}</span>
      <select id={id} value={value} disabled={update.isPending} onChange={(e) => update.mutate({ settings: { ...p.settings, [f.name]: e.target.value } })}>
        {f.options.map((o) => (
          <option key={o.value} value={o.value}>
            {o.label || (o.value === '' ? t('metadata.setting.default') : o.value)}
          </option>
        ))}
      </select>
      <small className="muted">{t(`metadata.setting.${f.name}Hint`, { defaultValue: '' })}</small>
    </label>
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
    <motion.form className="form key-form" onSubmit={submit} initial={{ opacity: 0, height: 0 }} animate={{ opacity: 1, height: 'auto' }} transition={{ duration: 0.2 }}>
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
          <button type="button" className="danger" disabled={update.isPending} onClick={remove}>
            {t(multi ? 'metadata.removeKeyMulti' : 'metadata.removeKey')}
          </button>
        )}
        <button className="primary" disabled={update.isPending || !filled}>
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
