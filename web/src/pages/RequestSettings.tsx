import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '../api/client'
import { CategoryPicker } from '../components/CategoryPicker'
import { ClientLogo } from '../components/ClientLogo'
import { ConfirmButton } from '../components/ConfirmButton'
import { Select } from '../components/Select'
import { segStyle } from '../components/seg'
import { Sheet } from '../components/Sheet'
import { TestStatus } from '../components/TestStatus'
import {
  CLIENT_KINDS,
  DEFAULT_URL,
  clientsKey,
  fieldsOf,
  categoriesKey,
  importTargetsKey,
  protocolOf,
  prowlarrKey,
  requestSettingsKey,
  type CategoryTree,
  type ClientKind,
  type DownloadClient,
  type ImportTargets,
  type PreferredProtocol,
  type ProwlarrSettings,
  type RequestSettings as RequestSettingsData,
  type TestResult,
} from '../api/requests'
import { errorText } from '../lib/errors'
import { LoadError } from '../components/LoadError'

/** Admin page: the connection to Prowlarr and to the download clients that requests use. */
export default function RequestSettings() {
  const { t } = useTranslation()
  return (
    <div className="admin-page req-wide">
      <div className="page-head">
        <div className="page-head-text">
          <h1 className="page-title">{t('requests.title')}</h1>
          <span className="page-meta">{t('requests.intro')}</span>
        </div>
      </div>
      <div className="dl-grid">
        <ProwlarrCard />
        <Clients />
        <ImportCard />
      </div>
    </div>
  )
}

function ProwlarrCard() {
  const { t } = useTranslation()
  const q = useQuery({ queryKey: prowlarrKey, queryFn: () => api<ProwlarrSettings>('GET', '/requests/prowlarr') })
  const [saved, setSaved] = useState(false)
  if (q.isError) return <p className="error">{errorText(t, q.error)}</p>
  if (!q.data) return <section className="card" aria-busy />
  // Remounted when the connection is created or removed, so the form starts from what the server has.
  return <ProwlarrForm key={String(q.data.configured)} stored={q.data} saved={saved} setSaved={setSaved} />
}

function ProwlarrForm({ stored, saved, setSaved }: { stored: ProwlarrSettings; saved: boolean; setSaved: (v: boolean) => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const [url, setUrl] = useState(stored.base_url)
  const [key, setKey] = useState('')
  const [enabled, setEnabled] = useState(stored.enabled)
  const [cats, setCats] = useState(stored.categories)
  const tree = useQuery({
    queryKey: [...categoriesKey, stored.base_url, stored.has_api_key],
    queryFn: () => api<CategoryTree>('POST', '/requests/prowlarr/categories', {}),
    staleTime: 5 * 60_000,
    retry: false,
  })
  // The list for the address and key as typed now, before they are saved.
  const reload = useMutation({
    mutationFn: () => api<CategoryTree>('POST', '/requests/prowlarr/categories', { base_url: url.trim(), api_key: key.trim() }),
    onSuccess: (data) => qc.setQueryData([...categoriesKey, stored.base_url, stored.has_api_key], data),
  })
  const save = useMutation({
    mutationFn: () =>
      api<ProwlarrSettings>('PUT', '/requests/prowlarr', {
        name: stored.name,
        base_url: url.trim(),
        api_key: key.trim(),
        enabled,
        categories: cats,
      }),
    onSuccess: (data) => {
      setKey('')
      setSaved(true)
      qc.setQueryData(prowlarrKey, data)
      qc.invalidateQueries({ queryKey: categoriesKey })
    },
  })
  const test = useMutation({ mutationFn: () => api<TestResult>('POST', '/requests/prowlarr/test', { base_url: url.trim(), api_key: key.trim() }) })
  const remove = useMutation({
    mutationFn: () => api('DELETE', '/requests/prowlarr'),
    onSuccess: () => {
      setSaved(false)
      qc.invalidateQueries({ queryKey: prowlarrKey })
    },
  })
  const ready = url.trim() !== '' && (key.trim() !== '' || stored.has_api_key)
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (ready) {
      setSaved(false)
      save.mutate()
    }
  }

  return (
    <form className="card set-form" onSubmit={submit} aria-labelledby="req-prowlarr">
      <div className="card-head dl-head">
        <div className="card-title">
          <h2 id="req-prowlarr">Prowlarr</h2>
          <p>{t('requests.prowlarr.intro')}</p>
        </div>
        <button
          type="button"
          className="switch"
          role="switch"
          aria-checked={enabled}
          aria-label={t('requests.prowlarr.enable')}
          title={t('requests.prowlarr.enable')}
          onClick={() => setEnabled(!enabled)}
        />
      </div>
      <div className="set-fields">
        <label>
          {t('requests.fields.url')}
          <input type="url" inputMode="url" autoCapitalize="none" spellCheck={false} autoComplete="off" placeholder="http://prowlarr:9696" value={url} onChange={(e) => setUrl(e.target.value)} />
        </label>
        <label>
          {t('requests.fields.apiKey')}
          <input
            type="password"
            autoComplete="new-password"
            autoCapitalize="none"
            spellCheck={false}
            data-1p-ignore
            value={key}
            placeholder={stored.has_api_key ? '••••••••••••' : ''}
            onChange={(e) => setKey(e.target.value)}
          />
          <small className="muted">{stored.has_api_key ? t('requests.keepSecret') : t('requests.prowlarr.keyHint')}</small>
        </label>
        <div className="set-group set-wide">
          <div className="set-group-head">
            <span className="sheet-label">{t('requests.prowlarr.categories')}</span>
            <button type="button" className="req-link set-reload" disabled={reload.isPending || url.trim() === '' || (key.trim() === '' && !stored.has_api_key)} onClick={() => reload.mutate()}>
              {reload.isPending ? t('requests.prowlarr.reloading') : t('requests.prowlarr.reload')}
            </button>
          </div>
          <p className="muted small">{t('requests.prowlarr.categoriesHint')}</p>
          {(() => {
            const data = reload.data ?? tree.data
            const items = data?.items ?? []
            if (!data && stored.configured && tree.isPending) return <p className="muted small" role="status">{t('requests.prowlarr.categoriesLoading')}</p>
            return (
              <>
                <div className="cat-grid">
                  {(['book', 'manga', 'comic'] as const).map((k) => (
                    <div key={k} className="cat-field">
                      <span className="cat-label">{t(`kinds.${k}`)}</span>
                      <CategoryPicker label={`${t('requests.prowlarr.categories')}: ${t(`kinds.${k}`)}`} value={cats[k]} tree={items} placeholder={t('requests.prowlarr.categoriesAll')} onChange={(v) => setCats({ ...cats, [k]: v })} />
                    </div>
                  ))}
                </div>
                {(!data || data.source === 'default') && <p className="muted small">{t('requests.prowlarr.categoriesDefault')}</p>}
              </>
            )
          })()}
        </div>
      </div>
      <TestStatus pending={test.isPending} result={test.data} error={test.error} />
      {save.isError && <p className="error">{errorText(t, save.error)}</p>}
      {saved && !save.isPending && !save.isError && (
        <p className="ok" role="status">
          {t('actions.saved')}
        </p>
      )}
      <div className="set-foot">
        {stored.configured && (
          <ConfirmButton label={t('requests.prowlarr.remove')} question={t('requests.prowlarr.removeConfirm')} disabled={remove.isPending} onConfirm={() => remove.mutate()} />
        )}
        <span className="set-foot-end">
          <button type="button" className="btn" disabled={test.isPending || !ready} onClick={() => test.mutate()}>
            {t('requests.test')}
          </button>
          <button className="btn primary" disabled={save.isPending || !ready}>
            {t('actions.save')}
          </button>
        </span>
      </div>
    </form>
  )
}

/** The logo of a kind of client. */
function KindIcon({ kind }: { kind: ClientKind }) {
  return <ClientLogo kind={kind} />
}

function Clients() {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const list = useQuery({ queryKey: clientsKey, queryFn: () => api<DownloadClient[]>('GET', '/requests/download-clients') })
  const [editing, setEditing] = useState<DownloadClient | 'new' | null>(null)
  const toggle = useMutation({
    mutationFn: (c: DownloadClient) =>
      api('PUT', `/requests/download-clients/${c.id}`, {
        name: c.name, kind: c.kind, base_url: c.base_url, username: c.username, category: c.category,
        priority: c.priority, remote_path: c.remote_path, local_path: c.local_path, remove_after_import: c.remove_after_import, enabled: !c.enabled,
      }),
    onSettled: () => qc.invalidateQueries({ queryKey: clientsKey }),
  })

  return (
    <section className="card" aria-labelledby="req-clients">
      <div className="card-head dl-head">
        <div className="card-title">
          <h2 id="req-clients">{t('requests.clients.title')}</h2>
          <p>{t('requests.clients.intro')}</p>
        </div>
        <button type="button" className="btn primary" onClick={() => setEditing('new')}>
          <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
            <path d="M12 5v14M5 12h14" />
          </svg>
          {t('requests.clients.add')}
        </button>
      </div>
      <PreferredProtocolSetting />
      {list.isError && <LoadError onRetry={() => void list.refetch()} />}
      {toggle.isError && <p className="error">{errorText(t, toggle.error)}</p>}
      {list.data && list.data.length === 0 && <p className="muted prov-empty">{t('requests.clients.empty')}</p>}
      <ul className="prov-list">
        {list.data?.map((c) => (
          <li key={c.id} className={c.enabled ? 'row prov' : 'row prov off'}>
            <KindIcon kind={c.kind} />
            <div className="row-text">
              <span className="row-title">
                {c.name}
                <span className="chip">{t(`requests.protocol.${c.protocol}`)}</span>
              </span>
              <span className="row-hint dl-url">
                {t(`requests.kind.${c.kind}`)} · {c.base_url}
              </span>
            </div>
            <div className="prov-ctl">
              <button type="button" className="btn" onClick={() => setEditing(c)} aria-label={t('requests.clients.editNamed', { name: c.name })}>
                {t('actions.edit')}
              </button>
              <button
                type="button"
                className="switch"
                role="switch"
                aria-checked={c.enabled}
                disabled={toggle.isPending}
                aria-label={t('requests.clients.use', { name: c.name })}
                onClick={() => toggle.mutate(c)}
              />
            </div>
          </li>
        ))}
      </ul>
      {editing && <ClientSheet key={editing === 'new' ? 'new' : editing.id} client={editing === 'new' ? null : editing} onClose={() => setEditing(null)} />}
    </section>
  )
}

const PREFERRED: PreferredProtocol[] = ['usenet', 'torrent', 'none']

/** Which protocol wins when two releases are otherwise equal (a bonus in the score, not a filter). */
function PreferredProtocolSetting() {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const q = useQuery({ queryKey: requestSettingsKey, queryFn: () => api<RequestSettingsData>('GET', '/requests/settings') })
  const save = useMutation({
    mutationFn: (p: PreferredProtocol) => api<RequestSettingsData>('PUT', '/requests/settings', { preferred_protocol: p }),
    onSuccess: (data) => qc.setQueryData(requestSettingsKey, data),
    onSettled: () => qc.invalidateQueries({ queryKey: requestSettingsKey }),
  })
  const current = save.isPending ? save.variables : q.data?.preferred_protocol
  return (
    <div className="set-prefer">
      <span className="sheet-label" id="req-prefer">
        {t('requests.prefer.title')}
      </span>
      <div className="seg" style={segStyle(PREFERRED.length, current ? PREFERRED.indexOf(current) : -1)} role="group" aria-labelledby="req-prefer">
        {PREFERRED.map((p) => (
          <button key={p} type="button" aria-pressed={current === p} disabled={!q.data} onClick={() => current !== p && save.mutate(p)}>
            {t(`requests.prefer.${p}`)}
          </button>
        ))}
      </div>
      <small className="muted">{t('requests.prefer.hint')}</small>
      {(q.isError || save.isError) && <p className="error">{errorText(t, save.error ?? q.error)}</p>}
    </div>
  )
}

type Draft = {
  name: string
  kind: ClientKind
  base_url: string
  username: string
  password: string
  api_key: string
  category: string
  enabled: boolean
  priority: string
  remote_path: string
  local_path: string
  remove_after_import: boolean
}

function ClientSheet({ client, onClose }: { client: DownloadClient | null; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const [d, setD] = useState<Draft>(
    client
      ? { ...client, password: '', api_key: '', priority: String(client.priority) }
      : { name: t('requests.kind.qbittorrent'), kind: 'qbittorrent', base_url: '', username: '', password: '', api_key: '', category: 'tsundoku', enabled: true, priority: '0', remote_path: '', local_path: '', remove_after_import: false },
  )
  const [nameTouched, setNameTouched] = useState(client !== null)
  const f = fieldsOf(d.kind)
  const hasMapping = d.remote_path !== '' || d.local_path !== '' || d.priority !== '0'
  // A stored secret of the same kind is kept when the field stays empty.
  const keeps = client !== null && client.kind === d.kind
  const needsSecret = d.kind === 'sabnzbd' ? !(keeps && client.has_api_key) && d.api_key.trim() === '' : d.kind === 'deluge' ? !(keeps && client?.has_password) && d.password === '' : false
  const ready = d.name.trim() !== '' && d.base_url.trim() !== '' && !needsSecret

  const body = () => ({
    name: d.name.trim(),
    kind: d.kind,
    base_url: d.base_url.trim(),
    username: f.username ? d.username.trim() : '',
    password: f.password ? d.password : '',
    api_key: f.apiKey ? d.api_key.trim() : '',
    category: d.category.trim(),
    enabled: d.enabled,
    priority: Number.parseInt(d.priority, 10) || 0,
    remote_path: d.remote_path.trim(),
    local_path: d.local_path.trim(),
    remove_after_import: d.remove_after_import,
  })
  const close = onClose
  const save = useMutation({
    mutationFn: () => (client ? api('PUT', `/requests/download-clients/${client.id}`, body()) : api('POST', '/requests/download-clients', body())),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: clientsKey })
      close()
    },
  })
  const test = useMutation({ mutationFn: () => api<TestResult>('POST', '/requests/download-clients/test', { ...body(), id: keeps ? client.id : 0 }) })
  const remove = useMutation({
    mutationFn: () => api('DELETE', `/requests/download-clients/${client!.id}`),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: clientsKey })
      close()
    },
  })
  const pickKind = (kind: ClientKind) => {
    const prevName = t(`requests.kind.${d.kind}`)
    // Usenet downloads are moved into the library, so they are removed afterwards unless that is changed; torrents keep seeding.
    const removeAfter = client && client.kind === kind ? d.remove_after_import : protocolOf(kind) === 'usenet'
    setD({ ...d, kind, remove_after_import: removeAfter, name: nameTouched && d.name !== prevName ? d.name : t(`requests.kind.${kind}`) })
    test.reset()
  }
  const set = <K extends keyof Draft>(k: K, v: Draft[K]) => setD({ ...d, [k]: v })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (ready && !save.isPending) save.mutate()
  }

  return (
    <Sheet
      open
      title={client ? client.name : t('requests.clients.add')}
      subtitle={t(`requests.protocol.${protocolOf(d.kind)}`)}
      onClose={onClose}
      footer={
        <>
          <button type="button" className="btn" onClick={close}>
            {t('actions.cancel')}
          </button>
          <button type="submit" form="dl-form" className="btn primary" disabled={!ready || save.isPending}>
            {t('actions.save')}
          </button>
        </>
      }
    >
      <form id="dl-form" className="form user-form" onSubmit={submit}>
        <section className="sheet-sec">
          <span className="sheet-label" id="dl-kind">
            {t('requests.fields.kind')}
          </span>
          <div className="chips kind-chips" role="group" aria-labelledby="dl-kind">
            {CLIENT_KINDS.map((k) => (
              <button key={k} type="button" className="chip" aria-pressed={d.kind === k} onClick={() => pickKind(k)}>
                {t(`requests.kind.${k}`)}
              </button>
            ))}
          </div>
          <small className="muted">{t(`requests.kindHint.${d.kind}`)}</small>
        </section>
        <section className="sheet-sec">
          <label>
            {t('requests.fields.name')}
            <input
              required
              value={d.name}
              onChange={(e) => {
                setNameTouched(true)
                set('name', e.target.value)
              }}
            />
          </label>
          <label>
            {t('requests.fields.url')}
            <input type="url" inputMode="url" required autoCapitalize="none" spellCheck={false} autoComplete="off" placeholder={DEFAULT_URL[d.kind]} value={d.base_url} onChange={(e) => set('base_url', e.target.value)} />
          </label>
          {f.username && (
            <label>
              {t('requests.fields.username')}
              <input autoCapitalize="none" spellCheck={false} autoComplete="off" data-1p-ignore value={d.username} onChange={(e) => set('username', e.target.value)} />
            </label>
          )}
          {f.password && (
            <label>
              {t('requests.fields.password')}
              <input
                type="password"
                autoComplete="new-password"
                data-1p-ignore
                value={d.password}
                placeholder={keeps && client.has_password ? '••••••••••••' : ''}
                onChange={(e) => set('password', e.target.value)}
              />
              <small className="muted">{keeps && client.has_password ? t('requests.keepSecret') : d.kind === 'deluge' ? t('requests.delugeHint') : t('requests.optionalHint')}</small>
            </label>
          )}
          {f.apiKey && (
            <label>
              {t('requests.fields.apiKey')}
              <input
                type="password"
                autoComplete="new-password"
                autoCapitalize="none"
                spellCheck={false}
                data-1p-ignore
                value={d.api_key}
                placeholder={keeps && client.has_api_key ? '••••••••••••' : ''}
                onChange={(e) => set('api_key', e.target.value)}
              />
              <small className="muted">{keeps && client.has_api_key ? t('requests.keepSecret') : t('requests.sabHint')}</small>
            </label>
          )}
          <label>
            {t(protocolOf(d.kind) === 'usenet' ? 'requests.fields.category' : 'requests.fields.label')}
            <input autoCapitalize="none" spellCheck={false} autoComplete="off" value={d.category} onChange={(e) => set('category', e.target.value)} />
            <small className="muted">{t('requests.categoryHint')}</small>
          </label>
        </section>
        <section className="sheet-sec">
          <div className="toggle">
            <span id="dl-enabled">{t('requests.fields.enabled')}</span>
            <button type="button" className="switch" role="switch" aria-checked={d.enabled} aria-labelledby="dl-enabled" onClick={() => set('enabled', !d.enabled)} />
          </div>
        </section>
        <section className="sheet-sec">
          <div className="toggle">
            <span id="dl-remove">{t('requests.fields.removeAfterImport')}</span>
            <button type="button" className="switch" role="switch" aria-checked={d.remove_after_import} aria-labelledby="dl-remove" aria-describedby="dl-remove-hint" onClick={() => set('remove_after_import', !d.remove_after_import)} />
          </div>
          <small id="dl-remove-hint" className="muted">
            {t(`requests.removeAfterImportHint.${protocolOf(d.kind)}`)}
          </small>
        </section>
        <section className="sheet-sec">
          <details className="req-adv" open={hasMapping}>
            <summary>{t('requests.advanced')}</summary>
            <div className="req-adv-body">
              <label>
                {t('requests.fields.priority')}
                <input type="number" inputMode="numeric" min={0} max={1000} value={d.priority} onChange={(e) => set('priority', e.target.value)} />
                <small className="muted">{t('requests.priorityHint')}</small>
              </label>
              <p className="muted small">{t('requests.mappingHint')}</p>
              <label>
                {t('requests.fields.remotePath')}
                <input autoCapitalize="none" spellCheck={false} autoComplete="off" placeholder="/downloads" value={d.remote_path} onChange={(e) => set('remote_path', e.target.value)} />
              </label>
              <label>
                {t('requests.fields.localPath')}
                <input autoCapitalize="none" spellCheck={false} autoComplete="off" placeholder="/data/downloads" value={d.local_path} onChange={(e) => set('local_path', e.target.value)} />
              </label>
            </div>
          </details>
        </section>
        <section className="sheet-sec test-row">
          <button type="button" className="btn" disabled={test.isPending || d.base_url.trim() === '' || needsSecret} onClick={() => test.mutate()}>
            {t('requests.test')}
          </button>
          <TestStatus pending={test.isPending} result={test.data} error={test.error} />
        </section>
        {save.isError && <p className="error">{errorText(t, save.error)}</p>}
      </form>
      {client && (
        <section className="sheet-sec user-danger">
          <ConfirmButton
            label={t('requests.clients.delete')}
            question={t('requests.clients.deleteConfirm', { name: client.name })}
            disabled={remove.isPending}
            onConfirm={() => remove.mutate()}
          />
          {remove.isError && <p className="error">{errorText(t, remove.error)}</p>}
        </section>
      )}
    </Sheet>
  )
}

/** Admin card: which managed library receives the finished downloads of each media type. */
function ImportCard() {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const q = useQuery({ queryKey: importTargetsKey, queryFn: () => api<ImportTargets>('GET', '/requests/import-targets') })
  const save = useMutation({
    mutationFn: (v: { kind: string; id: number | null }) => api<ImportTargets>('PUT', '/requests/import-targets', { [v.kind]: v.id }),
    onSuccess: (data) => qc.setQueryData(importTargetsKey, data),
    onSettled: () => qc.invalidateQueries({ queryKey: importTargetsKey }),
  })
  return (
    <section className="card dl-span" aria-labelledby="req-import">
      <div className="card-head">
        <div className="card-title">
          <h2 id="req-import">{t('requests.import.title')}</h2>
          <p>{t('requests.import.intro')}</p>
        </div>
      </div>
      {q.isError && <LoadError onRetry={() => void q.refetch()} />}
      <div className="import-grid">
        {q.data &&
          (['book', 'manga', 'comic'] as const).map((k) => {
            const c = q.data[k]
            const auto = c.selected === null
            const only = c.libraries.length === 1
            const options = [
              { value: 'auto', label: only ? t('requests.import.autoOne', { name: c.libraries[0].name }) : t('requests.import.auto') },
              ...c.libraries.map((l) => ({ value: String(l.id), label: l.name })),
            ]
            const warn = c.effective === null
            return (
              <div key={k} className="import-field">
                <span id={`imp-${k}`}>{t(`kinds.${k}`)}</span>
                <Select
                  size="form"
                  aria-labelledby={`imp-${k}`}
                  aria-describedby={`imp-${k}-hint`}
                  value={auto ? 'auto' : String(c.selected)}
                  disabled={save.isPending || c.libraries.length === 0}
                  options={options}
                  onChange={(v) => save.mutate({ kind: k, id: v === 'auto' ? null : Number(v) })}
                />
                <small id={`imp-${k}-hint`} className={warn ? 'import-warn' : 'muted'}>
                  {c.libraries.length === 0 ? t('requests.import.none') : warn ? t('requests.import.choose') : t('requests.import.ok')}
                </small>
              </div>
            )
          })}
      </div>
      {save.isError && <p className="error">{errorText(t, save.error)}</p>}
    </section>
  )
}
