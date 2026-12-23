import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { api, ApiError } from '../api/client'
import type { FsListing, Library, MediaKind } from '../api/libraries'
import type { MetadataProvider } from '../api/metadata'
import { CloseIcon, TickIcon } from '../components/icons'
import { Sheet } from '../components/Sheet'
import { errorText } from '../lib/errors'
import { AuthorOrderField, FilesSettings } from './FilesSettings'
import { filesBody, initialFiles, type FilesDraft, type TokenId } from './naming'
import { AlertIcon, ChevronIcon, FolderIcon, FolderPlusIcon, KindIcon, ModeIcon, RescanIcon } from '../components/libraryIcons'

const KIND_IDS: MediaKind[] = ['book', 'manga', 'comic']
const FORMATS: Record<MediaKind, string[]> = { book: ['epub', 'kepub', ''], manga: ['cbz', ''], comic: ['cbz', ''] }
/** Example layouts from docs/scanning.md; the texts are in the locale files (libraries.layouts.*). */
const LAYOUTS: Record<MediaKind, string[]> = {
  book: ['book1', 'book2'],
  manga: ['manga1'],
  comic: ['comic1'],
}

type Draft = { name: string; kind: MediaKind; mode: 'managed' | 'readonly'; folders: string[]; format: string; writeback: boolean; files: FilesDraft }

const overlaps = (a: string, b: string) => {
  const x = a.replace(/\/$/, '') + '/'
  const y = b.replace(/\/$/, '') + '/'
  return x.startsWith(y) || y.startsWith(x)
}
const inside = (child: string, parent: string) => (child.replace(/\/$/, '') + '/').startsWith(parent.replace(/\/$/, '') + '/')
const libPaths = (l: Library) => (l.paths && l.paths.length > 0 ? l.paths : l.root_path ? [l.root_path] : [])

/** Create or edit a library in a side sheet (bottom sheet on a phone). */
export function LibrarySheet(props: {
  library: Library | null
  libraries: Library[]
  onClose: () => void
  onDone: (toast: string) => void
  onRemove: (l: Library) => void
}) {
  const { library, libraries, onClose, onDone, onRemove } = props
  const { t } = useTranslation()
  const qc = useQueryClient()
  const label = (id: TokenId) => t(`libraries.tokens.${id}`)
  const [d, setD] = useState<Draft>(() =>
    library
      ? { name: library.name, kind: library.kind, mode: library.mode, folders: libPaths(library), format: library.target_format ?? '', writeback: library.writeback, files: initialFiles(library, library.kind, label) }
      : { name: '', kind: 'book', mode: 'readonly', folders: [], format: '', writeback: true, files: initialFiles(null, 'book', label) },
  )
  const [browsing, setBrowsing] = useState(!library)
  const [path, setPath] = useState('/')
  const edit = !!library
  const set = (patch: Partial<Draft>) => setD((x) => ({ ...x, ...patch }))

  const providers = useQuery({ queryKey: ['metadata', 'providers'], queryFn: () => api<MetadataProvider[]>('GET', '/metadata/providers') })
  const active = (providers.data ?? [])
    .filter((p) => p.enabled && p.media_types.includes(d.kind))
    .sort((a, b) => (a.priority[d.kind] ?? 0) - (b.priority[d.kind] ?? 0))

  const done = (text: string) => {
    qc.invalidateQueries({ queryKey: ['libraries'] })
    onDone(text)
  }
  const body = () => ({
    name: d.name.trim(),
    mode: d.mode,
    paths: d.folders,
    target_format: d.mode === 'managed' ? d.format : '',
    naming_author: d.files.author, // every library has it: it also decides how author names are shown
    // Conversion and naming settings only mean something for managed libraries; the others keep what they have.
    ...(d.mode === 'managed' ? filesBody(d.files, label) : {}),
  })
  const save = useMutation({
    mutationFn: async () => {
      if (library) {
        await api('PATCH', `/libraries/${library.id}`, { ...body(), writeback: d.writeback })
        return t('libraries.toast.saved', { name: d.name.trim() })
      }
      await api<Library>('POST', '/libraries', { ...body(), kind: d.kind, writeback: d.writeback })
      return t('libraries.toast.created', { name: d.name.trim() })
    },
    onSuccess: done,
  })
  const rescan = useMutation({
    mutationFn: () => api('POST', `/libraries/${library!.id}/scan?force=1`),
    onSuccess: () => done(t('libraries.toast.rescan', { name: library!.name })),
  })

  const others = libraries.filter((l) => l.id !== library?.id)
  const reason = (() => {
    if (path === '/') return t('libraries.browse.errRoot')
    const hit = others.find((l) => libPaths(l).some((p) => overlaps(path, p)))
    if (hit) return t('libraries.browse.errLibrary', { name: hit.name })
    if (d.folders.some((f) => overlaps(path, f))) return t('libraries.browse.errChosen')
    return ''
  })()
  const pick = () => {
    if (reason) return
    set({ folders: [...d.folders, path] })
    setBrowsing(false)
  }
  const kindLabel = t(`kinds.${d.kind}`)
  const canSave = d.name.trim() !== '' && d.folders.length > 0 && !save.isPending
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (canSave) save.mutate()
  }
  const error = save.error ?? rescan.error

  return (
    <Sheet
      open
      className="lb-sheet"
      title={library ? library.name : t('libraries.newTitle')}
      subtitle={library ? t('libraries.editSub') : t('libraries.newSub')}
      onClose={onClose}
      footer={
        <>
          {library && (
            <button type="button" className="lb-link danger" onClick={() => onRemove(library)}>
              {t('libraries.remove')}
            </button>
          )}
          <button type="button" className="btn" onClick={onClose}>
            {t('actions.cancel')}
          </button>
          <button type="submit" form="lb-form" className="btn primary" disabled={!canSave}>
            {edit ? t('libraries.save') : t('libraries.createAndScan')}
          </button>
        </>
      }
    >
      <form id="lb-form" className="form lb-form" onSubmit={submit}>
        <section className="sheet-sec">
          <label>
            {t('libraries.name')}
            <input value={d.name} placeholder={t('libraries.namePlaceholder')} autoComplete="off" onChange={(e) => set({ name: e.target.value })} />
          </label>
        </section>

        <section className="sheet-sec" aria-labelledby="lb-h-kind">
          <h3 className="sheet-label" id="lb-h-kind">
            {t('libraries.content')}
          </h3>
          <div className="tiles lb-tiles" role="group" aria-labelledby="lb-h-kind">
            {KIND_IDS.map((k) => (
              <Tile key={k} on={d.kind === k} disabled={edit} onClick={() => set({ kind: k, format: '', files: initialFiles(null, k, label) })}>
                <KindIcon kind={k} size={22} />
                <b>{t(`kinds.${k}`)}</b>
                <span className="lb-tile-hint lb-long">{t(`libraries.kindLong.${k}`)}</span>
                <span className="lb-tile-hint lb-short">{t(`libraries.kindShort.${k}`)}</span>
              </Tile>
            ))}
          </div>
          <small className="muted">{edit ? t('libraries.kindHintEdit') : t('libraries.kindHintNew')}</small>
        </section>

        <section className="sheet-sec" aria-labelledby="lb-h-folders">
          <h3 className="sheet-label" id="lb-h-folders">
            {t('libraries.folders')}
          </h3>
          {d.folders.length > 0 && (
            <ul className="lb-folders">
              {d.folders.map((f) => (
                <li key={f} className="lb-folder">
                  <FolderIcon />
                  <code className="lb-cut" title={f}>
                    <bdi>{f}</bdi>
                  </code>
                  <button type="button" className="btn icon sm" aria-label={t('libraries.removeFolder', { path: f })} onClick={() => set({ folders: d.folders.filter((x) => x !== f) })}>
                    <CloseIcon />
                  </button>
                </li>
              ))}
            </ul>
          )}
          {browsing ? (
            <FolderBrowser
              path={path}
              setPath={setPath}
              chosen={d.folders}
              ownId={library?.id}
              reason={reason}
              onPick={pick}
              onCancel={() => setBrowsing(false)}
            />
          ) : (
            <div>
              <button type="button" className="btn" onClick={() => setBrowsing(true)}>
                <FolderPlusIcon />
                {d.folders.length > 0 ? t('libraries.pickMore') : t('libraries.pickFolder')}
              </button>
            </div>
          )}
          <div className="row-text lb-layout">
            <span className="row-title">{t('libraries.howRead')}</span>
            <span className="row-hint">{t(`libraries.layoutHint.${d.kind}`)}</span>
            <span className="lb-paths">
              {LAYOUTS[d.kind].map((p) => (
                <code key={p} className="lb-path">
                  {t(`libraries.layouts.${p}`)}
                </code>
              ))}
            </span>
          </div>
          <small className="muted">{t('libraries.overlapHint')}</small>
        </section>

        <section className="sheet-sec" aria-labelledby="lb-h-mode">
          <h3 className="sheet-label" id="lb-h-mode">
            {t('libraries.files')}
          </h3>
          <div className="tiles lb-tiles two" role="group" aria-labelledby="lb-h-mode">
            {(['readonly', 'managed'] as const).map((m) => (
              <Tile key={m} on={d.mode === m} onClick={() => set({ mode: m })}>
                <ModeIcon managed={m === 'managed'} size={22} />
                <b>{t(`libraries.mode.${m}`)}</b>
                <span className="lb-tile-hint">{t(`libraries.modeHint.${m}`)}</span>
              </Tile>
            ))}
          </div>
        </section>

        <section className="sheet-sec">
          <AuthorOrderField value={d.files.author} onChange={(author) => setD((x) => ({ ...x, files: { ...x.files, author } }))} />
        </section>

        {d.mode === 'managed' && (
          <section className="sheet-sec" aria-labelledby="lb-h-format">
            <h3 className="sheet-label" id="lb-h-format">
              {t('libraries.format')}
            </h3>
            <div className="chips lb-chips" role="group" aria-labelledby="lb-h-format">
              {FORMATS[d.kind].map((f) => (
                <button key={f} type="button" className="chip" aria-pressed={d.format === f} onClick={() => set({ format: f })}>
                  {d.format === f && <TickIcon size={13} />}
                  {t(`libraries.formats.${f === '' ? 'keep' : f}`)}
                </button>
              ))}
            </div>
            <small className="muted">{t(d.kind === 'book' ? 'libraries.formatHint.book' : 'libraries.formatHint.other')}</small>
            <FilesSettings kind={d.kind} libraryId={library?.id} value={d.files} onChange={(patch) => setD((x) => ({ ...x, files: { ...x.files, ...patch } }))} />
            <div className="toggle">
              <span className="row-text">
                <span className="row-title" id="lb-wb">
                  {t('libraries.writeback')}
                </span>
                <span className="row-hint">{t(`libraries.writebackHint.${d.kind}`)}</span>
              </span>
              <button type="button" className="switch" role="switch" aria-checked={d.writeback} aria-labelledby="lb-wb" onClick={() => set({ writeback: !d.writeback })} />
            </div>
          </section>
        )}

        <section className="sheet-sec" aria-labelledby="lb-h-meta">
          <h3 className="sheet-label" id="lb-h-meta">
            {t('libraries.metadata')}
          </h3>
          <div className="lb-row">
            <span className="row-text">
              <span className="row-title">{t('libraries.providersFor', { kind: kindLabel })}</span>
              <span className="row-hint">{providers.data && active.length === 0 ? t('libraries.noProviders') : active.map((p) => p.name).join(', ')}</span>
              <span className="row-hint">{t('libraries.providersOrder')}</span>
            </span>
            <Link to="/admin/metadata" className="btn">
              {t('libraries.providersChange')}
            </Link>
          </div>
        </section>

        {library && (
          <section className="sheet-sec" aria-labelledby="lb-h-scan">
            <h3 className="sheet-label" id="lb-h-scan">
              {t('libraries.scanSection')}
            </h3>
            <div className="lb-row">
              <span className="row-text">
                <span className="row-title">{t('libraries.fullTitle')}</span>
                <span className="row-hint">{t('libraries.fullHint')}</span>
              </span>
              <button type="button" className="btn" disabled={rescan.isPending || !!library.scan?.running} onClick={() => rescan.mutate()}>
                <RescanIcon />
                {t('libraries.fullButton')}
              </button>
            </div>
          </section>
        )}
        {error && <p className="error">{errorText(t, error)}</p>}
      </form>
    </Sheet>
  )
}

/** A choice with icon, label and description. The selected one is filled and carries a check mark. */
function Tile({ on, disabled, onClick, children }: { on: boolean; disabled?: boolean; onClick: () => void; children: ReactNode }) {
  return (
    <button type="button" className="tile lb-tile" aria-pressed={on} disabled={disabled} onClick={onClick}>
      {children}
      {on && (
        <span className="lb-tick" aria-hidden="true">
          <TickIcon size={14} />
        </span>
      )}
    </button>
  )
}

function FolderBrowser(props: {
  path: string
  setPath: (p: string) => void
  chosen: string[]
  ownId?: number
  reason: string
  onPick: () => void
  onCancel: () => void
}) {
  const { path, setPath, chosen, ownId, reason, onPick, onCancel } = props
  const { t } = useTranslation()
  const dirs = useQuery({ queryKey: ['fs', path], queryFn: () => api<FsListing>('GET', `/fs/dirs?path=${encodeURIComponent(path)}`) })
  const parts = path === '/' ? [] : path.slice(1).split('/')
  const crumbs = [{ label: t('libraries.browse.root'), to: '/' }, ...parts.map((p, i) => ({ label: p, to: '/' + parts.slice(0, i + 1).join('/') }))]

  return (
    <div className="lb-browse">
      <nav className="lb-crumbs" aria-label={t('libraries.browse.path')}>
        {crumbs.map((c, i) => (
          <span key={c.to} className="lb-crumb">
            {i > 0 && <i aria-hidden="true">/</i>}
            <button type="button" aria-current={i === crumbs.length - 1 ? 'location' : undefined} onClick={() => setPath(c.to)}>
              {c.label}
            </button>
          </span>
        ))}
      </nav>
      <div className="lb-dirs" aria-busy={dirs.isFetching}>
        {dirs.data?.dirs.map((x) => {
          const owner = x.library ?? x.inside_library
          const other = owner && owner.id !== ownId ? owner : null
          const mine = chosen.some((f) => inside(x.path, f))
          const parentOf = x.contains_library && x.contains_library.id !== ownId ? x.contains_library : null
          const note = other ? t('libraries.browse.belongsTo', { name: other.name }) : mine ? t('libraries.browse.chosen') : ''
          return (
            <button key={x.path} type="button" className="lb-dir" disabled={!!note} onClick={() => setPath(x.path)}>
              <FolderIcon />
              <span className="lb-grow">{x.name}</span>
              {note ? (
                <small>{note}</small>
              ) : (
                <>
                  {parentOf && <small>{t('libraries.browse.contains', { name: parentOf.name })}</small>}
                  <ChevronIcon />
                </>
              )}
            </button>
          )
        })}
        {dirs.data && dirs.data.dirs.length === 0 && <div className="lb-none">{t('libraries.browse.none')}</div>}
        {dirs.data?.truncated && <div className="lb-none">{t('libraries.browse.truncated')}</div>}
        {dirs.isPending && <div className="lb-none">{t('libraries.browse.loading')}</div>}
        {dirs.isError && <div className="lb-none error">{dirs.error instanceof ApiError ? dirs.error.message : t('libraries.browse.error')}</div>}
      </div>
      <div className="lb-bfoot">
        <code className="lb-cut" title={path}>
          <bdi>{path}</bdi>
        </code>
        <button type="button" className="btn" onClick={onCancel}>
          {t('actions.cancel')}
        </button>
        <button type="button" className="btn primary" disabled={!!reason} onClick={onPick}>
          {t('libraries.browse.choose')}
        </button>
      </div>
      {reason && (
        <p className="lb-err" role="status">
          <AlertIcon />
          {reason}
        </p>
      )}
    </div>
  )
}
