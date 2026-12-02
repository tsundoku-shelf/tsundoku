import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { motion } from 'motion/react'
import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '../api'
import { ConfirmButton } from '../components/ConfirmButton'
import { Sheet } from '../components/Sheet'
import { TestStatus } from '../components/TestStatus'
import {
  CLIENT_KINDS,
  DEFAULT_URL,
  clientsKey,
  fieldsOf,
  formatCategories,
  parseCategories,
  protocolOf,
  prowlarrKey,
  type ClientKind,
  type DownloadClient,
  type ProwlarrSettings,
  type TestResult,
} from '../requests'
import { errorText } from './errors'

/** Admin page: the connection to Prowlarr and to the download clients that requests use. */
export default function RequestSettings() {
  const { t } = useTranslation()
  return (
    <>
      <div className="title-row">
        <h1>{t('requests.title')}</h1>
      </div>
      <p className="muted">{t('requests.intro')}</p>
      <motion.section aria-labelledby="req-prowlarr" initial={{ opacity: 0, y: 12 }} animate={{ opacity: 1, y: 0 }} transition={{ duration: 0.3, delay: 0.05 }}>
        <ProwlarrCard />
      </motion.section>
      <motion.section aria-labelledby="req-clients" initial={{ opacity: 0, y: 12 }} animate={{ opacity: 1, y: 0 }} transition={{ duration: 0.3, delay: 0.12 }}>
        <Clients />
      </motion.section>
    </>
  )
}

function ProwlarrCard() {
  const { t } = useTranslation()
  const q = useQuery({ queryKey: prowlarrKey, queryFn: () => api<ProwlarrSettings>('GET', '/requests/prowlarr') })
  const [saved, setSaved] = useState(false)
  if (q.isError) return <p className="error">{errorText(t, q.error)}</p>
  if (!q.data) return <div className="card" aria-busy />
  // Remounted when the connection is created or removed, so the form starts from what the server has.
  return <ProwlarrForm key={String(q.data.configured)} stored={q.data} saved={saved} setSaved={setSaved} />
}

function ProwlarrForm({ stored, saved, setSaved }: { stored: ProwlarrSettings; saved: boolean; setSaved: (v: boolean) => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const [url, setUrl] = useState(stored.base_url)
  const [key, setKey] = useState('')
  const [enabled, setEnabled] = useState(stored.enabled)
  const [cats, setCats] = useState({
    book: formatCategories(stored.categories.book),
    manga: formatCategories(stored.categories.manga),
    comic: formatCategories(stored.categories.comic),
  })
  const save = useMutation({
    mutationFn: () =>
      api<ProwlarrSettings>('PUT', '/requests/prowlarr', {
        name: stored.name,
        base_url: url.trim(),
        api_key: key.trim(),
        enabled,
        categories: { book: parseCategories(cats.book), manga: parseCategories(cats.manga), comic: parseCategories(cats.comic) },
      }),
    onSuccess: (data) => {
      setKey('')
      setSaved(true)
      qc.setQueryData(prowlarrKey, data)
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
    <form className="card form" onSubmit={submit} aria-labelledby="req-prowlarr">
      <div className="card-head">
        <h2 id="req-prowlarr">Prowlarr</h2>
        <label className="switch" title={t('requests.prowlarr.enable')}>
          <input type="checkbox" role="switch" checked={enabled} aria-label={t('requests.prowlarr.enable')} onChange={(e) => setEnabled(e.target.checked)} />
          <span className="slider" aria-hidden="true" />
        </label>
      </div>
      <p className="muted small">{t('requests.prowlarr.intro')}</p>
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
      <fieldset>
        <legend>{t('requests.prowlarr.categories')}</legend>
        <p className="muted small">{t('requests.prowlarr.categoriesHint')}</p>
        <div className="cat-grid">
          {(['book', 'manga', 'comic'] as const).map((k) => (
            <label key={k}>
              {t(`kinds.${k}`)}
              <input inputMode="numeric" autoComplete="off" spellCheck={false} placeholder="7020" value={cats[k]} onChange={(e) => setCats({ ...cats, [k]: e.target.value })} />
            </label>
          ))}
        </div>
      </fieldset>
      <TestStatus pending={test.isPending} result={test.data} error={test.error} />
      {save.isError && <p className="error">{errorText(t, save.error)}</p>}
      {saved && !save.isPending && !save.isError && (
        <p className="ok" role="status">
          {t('actions.saved')}
        </p>
      )}
      <div className="buttons form-buttons">
        {stored.configured && (
          <ConfirmButton label={t('requests.prowlarr.remove')} question={t('requests.prowlarr.removeConfirm')} disabled={remove.isPending} onConfirm={() => remove.mutate()} />
        )}
        <button type="button" disabled={test.isPending || !ready} onClick={() => test.mutate()}>
          {t('requests.test')}
        </button>
        <button className="primary" disabled={save.isPending || !ready}>
          {t('actions.save')}
        </button>
      </div>
    </form>
  )
}

/** A short mark for a kind of client; the protocol decides its colour. */
function KindIcon({ kind }: { kind: ClientKind }) {
  const { t } = useTranslation()
  const mark: Record<ClientKind, string> = { qbittorrent: 'qB', transmission: 'Tr', deluge: 'De', sabnzbd: 'SAB', nzbget: 'NZB' }
  return (
    <span className={`kind-icon ${protocolOf(kind)}`} role="img" aria-label={t(`requests.kind.${kind}`)}>
      {mark[kind]}
    </span>
  )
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
        priority: c.priority, remote_path: c.remote_path, local_path: c.local_path, enabled: !c.enabled,
      }),
    onSettled: () => qc.invalidateQueries({ queryKey: clientsKey }),
  })

  return (
    <>
      <div className="section-head">
        <h2 id="req-clients" className="label">
          {t('requests.clients.title')}
        </h2>
        <button type="button" className="primary" onClick={() => setEditing('new')}>
          {t('requests.clients.add')}
        </button>
      </div>
      <p className="muted small clients-intro">{t('requests.clients.intro')}</p>
      {list.isError && <p className="error">{t('errors.network')}</p>}
      {toggle.isError && <p className="error">{errorText(t, toggle.error)}</p>}
      {list.data && list.data.length === 0 && <p className="muted empty">{t('requests.clients.empty')}</p>}
      <ul className="prov-list">
        {list.data?.map((c) => (
          <li key={c.id} className={c.enabled ? 'prov dl' : 'prov dl off'}>
            <div className="dl-main">
              <KindIcon kind={c.kind} />
              <div className="dl-text">
                <h3>
                  {c.name}
                  <span className="badge">{t(`requests.protocol.${c.protocol}`)}</span>
                </h3>
                <p className="muted small dl-url">
                  {t(`requests.kind.${c.kind}`)} · {c.base_url}
                </p>
              </div>
              <div className="dl-ctl">
                <label className="switch">
                  <input
                    type="checkbox"
                    role="switch"
                    checked={c.enabled}
                    disabled={toggle.isPending}
                    aria-label={t('requests.clients.use', { name: c.name })}
                    onChange={() => toggle.mutate(c)}
                  />
                  <span className="slider" aria-hidden="true" />
                </label>
                <button type="button" onClick={() => setEditing(c)} aria-label={t('requests.clients.editNamed', { name: c.name })}>
                  {t('actions.edit')}
                </button>
              </div>
            </div>
          </li>
        ))}
      </ul>
      {editing && <ClientSheet key={editing === 'new' ? 'new' : editing.id} client={editing === 'new' ? null : editing} onClose={() => setEditing(null)} />}
    </>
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
}

function ClientSheet({ client, onClose }: { client: DownloadClient | null; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const [d, setD] = useState<Draft>(
    client
      ? { ...client, password: '', api_key: '', priority: String(client.priority) }
      : { name: t('requests.kind.qbittorrent'), kind: 'qbittorrent', base_url: '', username: '', password: '', api_key: '', category: 'tsundoku', enabled: true, priority: '0', remote_path: '', local_path: '' },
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
    setD({ ...d, kind, name: nameTouched && d.name !== prevName ? d.name : t(`requests.kind.${kind}`) })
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
      className="dl-sheet"
      footer={
        <div className="sheet-foot-slot">
          <button type="button" onClick={close}>
            {t('actions.cancel')}
          </button>
          <button type="submit" form="dl-form" className="primary" disabled={!ready || save.isPending}>
            {t('actions.save')}
          </button>
        </div>
      }
    >
      <form id="dl-form" className="form" onSubmit={submit}>
        <fieldset className="kind-picker">
          <legend>{t('requests.fields.kind')}</legend>
          <div className="chips" role="radiogroup" aria-label={t('requests.fields.kind')}>
            {CLIENT_KINDS.map((k) => (
              <button key={k} type="button" role="radio" aria-checked={d.kind === k} aria-pressed={d.kind === k} className="chip" onClick={() => pickKind(k)}>
                {t(`requests.kind.${k}`)}
              </button>
            ))}
          </div>
          <small className="muted">{t(`requests.kindHint.${d.kind}`)}</small>
        </fieldset>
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
        <label className="check">
          <input type="checkbox" checked={d.enabled} onChange={(e) => set('enabled', e.target.checked)} />
          {t('requests.fields.enabled')}
        </label>

        <details className="advanced" open={hasMapping}>
          <summary>{t('requests.advanced')}</summary>
          <div className="form advanced-body">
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

        <div className="test-row">
          <button type="button" disabled={test.isPending || d.base_url.trim() === '' || needsSecret} onClick={() => test.mutate()}>
            {t('requests.test')}
          </button>
          <TestStatus pending={test.isPending} result={test.data} error={test.error} />
        </div>
        {save.isError && <p className="error">{errorText(t, save.error)}</p>}
        {client && (
          <div className="danger-zone">
            <ConfirmButton
              label={t('requests.clients.delete')}
              question={t('requests.clients.deleteConfirm', { name: client.name })}
              disabled={remove.isPending}
              onConfirm={() => remove.mutate()}
            />
            {remove.isError && <p className="error">{errorText(t, remove.error)}</p>}
          </div>
        )}
      </form>
    </Sheet>
  )
}
