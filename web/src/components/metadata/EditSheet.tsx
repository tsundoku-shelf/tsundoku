import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useRef, useState, type RefObject } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { api, ApiError, apiUpload } from '../../api/client'
import type { BookFile } from '../../api/conversions'
import type { DupFinding } from '../../api/libraries'
import { DuplicateCoverBookSheet } from '../DuplicateCovers'
import { base as apiBase, bustCover, entryKey, SEARCHABLE, useEntry, type MetadataEntry, type TargetType } from '../../api/metadata'
import { errorText } from '../../lib/errors'
import '../../pages/conversions.css'
import { Spinner } from '../busy'
import { ResetIcon, SearchIcon, UploadIcon } from '../icons'
import { useOnce } from '../useOnce'
import { Sheet } from '../Sheet'
import { StatusNote } from '../StatusNote'
import { Cover } from '../shelf/Cover'
import { BannerSection } from './BannerSection'
import { ChangeMenu, type ChangeItem } from './ChangeMenu'
import { ProviderStrip } from './ProviderStrip'
import { FieldRow, FreshMark, Origin } from './FieldRow'
import { MatchProgress, type MatchResult, type MatchRun } from './MatchProgress'
import { applyPatch, diff, GROUPS, toForm, validate, type Form, type FormValue } from './form'
import { CoverPicker } from './CoverPicker'
import { FieldSearchSheet } from './FieldSearchSheet'
import { IdentifyDialog } from './IdentifyDialog'

/**
 * Edits the metadata of a series or a volume. Edited values become manual and are never replaced by
 * providers; a lock keeps a field fixed even while it is empty. Only librarians and admins get here.
 */
export function EditSheet({ type, id, title, onClose, stacked = false }: { type: TargetType; id: number; title: string; onClose: () => void; stacked?: boolean }) {
  const { t } = useTranslation()
  const entry = useEntry(type, id)
  const guard = useRef<() => boolean>(() => true)
  const [slot, setSlot] = useState<HTMLElement | null>(null)
  return (
    <Sheet open headerExtra={<span ref={setSlot} className="sheet-head-slot" />} title={t(type === 'series' ? 'metadata.edit.titleSeries' : 'metadata.edit.titleBook')} subtitle={title} stacked={stacked} className="edit-sheet" onClose={() => guard.current() && onClose()}>
      {entry.isPending && <p className="muted" aria-busy>{t('library.loading')}</p>}
      {entry.isError && <p className="error">{errorText(t, entry.error)}</p>}
      {entry.data && <EditForm type={type} id={id} title={title} initial={entry.data} onClose={onClose} guardRef={guard} slot={slot} />}
    </Sheet>
  )
}

function EditForm({ type, id, title, initial, onClose, guardRef, slot }: { type: TargetType; id: number; title: string; initial: MetadataEntry; onClose: () => void; guardRef: RefObject<() => boolean>; slot: HTMLElement | null }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const key = entryKey(type, id)
  const path = apiBase(type, id)
  // The cache entry follows saves and resets while the sheet is open; the form keeps what was typed.
  const cached = qc.getQueryData<MetadataEntry>(key) ?? initial
  const [baseForm, setBase] = useState<Form>(() => toForm(type, initial))
  const [form, setForm] = useState<Form>(() => toForm(type, initial))
  const [baseLocked, setBaseLocked] = useState<string[]>(initial.locked)
  const [locked, setLocked] = useState<string[]>(initial.locked)
  const [errors, setErrors] = useState<Record<string, string>>({})
  const [identify, setIdentify] = useState(false)
  // The field whose search is open, and the fields a single take has just filled (field -> provider name).
  const [searching, setSearching] = useState<string | null>(null)
  const [taken, setTaken] = useState<Record<string, string>>({})
  const [covers, setCovers] = useState(false)
  const [note, setNote] = useState<string | null>(null)
  const [run, setRun] = useState<MatchRun | null>(null)
  const [result, setResult] = useState<MatchResult | null>(null)
  const file = useRef<HTMLInputElement>(null)
  const entry = cached

  const patch = diff(type, baseForm, form)
  const lockChanges = Object.fromEntries([...new Set([...locked, ...baseLocked])].filter((f) => locked.includes(f) !== baseLocked.includes(f)).map((f) => [f, locked.includes(f)]))
  const dirty = Object.keys(patch).length > 0 || Object.keys(lockChanges).length > 0

  const invalidate = () => {
    void qc.invalidateQueries({ queryKey: ['series'] })
    void qc.invalidateQueries({ queryKey: ['book'] })
    void qc.invalidateQueries({ queryKey: ['library'] })
    void qc.invalidateQueries({ queryKey: ['libraries'] })
  }
  /** Takes over what the server says about one field, e.g. after a reset. */
  const sync = (e: MetadataEntry, fields: string[]) => {
    qc.setQueryData(key, e)
    const fresh = toForm(type, e)
    setBase((b) => ({ ...b, ...Object.fromEntries(fields.map((f) => [f, fresh[f]])) }))
    setForm((f) => ({ ...f, ...Object.fromEntries(fields.map((n) => [n, fresh[n]])) }))
  }

  const save = useMutation({
    mutationFn: (body: Record<string, unknown>) => api<MetadataEntry>('PATCH', `${path}/metadata`, body),
    onMutate: async (body) => {
      await qc.cancelQueries({ queryKey: key })
      const previous = qc.getQueryData<MetadataEntry>(key)
      if (previous) qc.setQueryData(key, applyPatch(previous, body, locked))
      return { previous }
    },
    onError: (err, _body, ctx) => {
      if (ctx?.previous) qc.setQueryData(key, ctx.previous)
      if (err instanceof ApiError && err.status === 400 && err.field) setErrors({ [err.field]: err.message })
    },
    onSuccess: (e) => {
      qc.setQueryData(key, e)
      invalidate()
      onClose()
    },
  })

  const reset = useMutation({
    mutationFn: (field: string) => api<MetadataEntry>('POST', `${path}/metadata/reset/${field}`),
    onSuccess: (e, field) => {
      sync(e, [field])
      if (field === 'cover') bustCover(e.cover_url)
      invalidate()
      setNote(t('metadata.edit.resetDone'))
      // A provider may fill the field again once the refresh has run.
      for (const ms of [2500, 7000]) setTimeout(() => void qc.invalidateQueries({ queryKey: key }), ms)
    },
  })

  const upload = useMutation({
    mutationFn: (f: File) => apiUpload<MetadataEntry>('PUT', `${path}/cover`, f),
    onSuccess: (e) => {
      bustCover(e.cover_url)
      qc.setQueryData(key, e)
      invalidate()
      setNote(null)
    },
  })

  const refresh = useMutation({
    mutationFn: () => api('POST', `${path}/metadata/refresh`),
    onSuccess: () => {
      setNote(t('metadata.edit.refreshQueued'))
      for (const ms of [2500, 7000, 15000]) setTimeout(() => { void qc.invalidateQueries({ queryKey: key }); invalidate() }, ms)
    },
  })

  // A confirmation is only a hint: it fades out by itself.
  useEffect(() => {
    if (!note) return
    const id = setTimeout(() => setNote(null), 9000)
    return () => clearTimeout(id)
  }, [note])

  const once = useOnce()
  const submit = () => {
    const found = validate(type, form, t, Object.keys(patch))
    setErrors(found)
    if (Object.keys(found).length > 0) {
      document.getElementById('edit-form')?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()
      return
    }
    if (save.isPending) return
    once(() => save.mutateAsync({ ...patch, ...(Object.keys(lockChanges).length > 0 ? { locked: lockChanges } : {}) }).catch(() => undefined))
  }

  // The sheet's own close button and Escape ask before throwing away what was typed.
  useEffect(() => {
    guardRef.current = () => !dirty || window.confirm(t('metadata.edit.discard'))
    return () => {
      guardRef.current = () => true
    }
  })

  /** The match job is done: take over what it filled, except where the user has typed meanwhile. */
  const matched = (r: MatchResult) => {
    setResult(r)
    const untouched = r.all.filter((f) => JSON.stringify(form[f]) === JSON.stringify(baseForm[f]))
    sync(r.entry, untouched)
    if (r.cover) bustCover(r.entry.cover_url)
    invalidate()
  }
  const freshOf = (f: string) => {
    if (taken[f]) return taken[f]
    const o = result?.entry.origins[f]
    return run && result?.all.includes(f) && o && !['file', 'nfo', 'manual'].includes(o) ? run.providerName : undefined
  }
  const toggle = (f: string) => setLocked((l) => (l.includes(f) ? l.filter((x) => x !== f) : [...l, f]))
  const set = (name: string, v: FormValue) => {
    setForm((f) => ({ ...f, [name]: v }))
    setErrors((e) => {
      if (!e[name]) return e
      const { [name]: _gone, ...rest } = e
      return rest
    })
  }
  const askReset = (field: string) => {
    const origin = entry.origins[field]
    if ((origin === 'file' || origin === 'nfo') && !window.confirm(t('metadata.edit.resetConfirm'))) return
    once(() => reset.mutateAsync(field).catch(() => undefined))
  }
  const canReset = (field: string) => ['file', 'nfo', 'manual'].includes(entry.origins[field])

  const coverItems: ChangeItem[] = [
    { id: 'search', icon: <SearchIcon />, label: t('metadata.edit.coverMenu.search'), description: t('metadata.edit.coverMenu.searchDesc'), onSelect: () => setCovers(true) },
    { id: 'upload', icon: <UploadIcon size={18} />, label: t('metadata.edit.coverMenu.upload'), description: t('metadata.edit.coverMenu.uploadDesc'), onSelect: () => file.current?.click() },
    ...(entry.origins.cover && entry.origins.cover !== 'file'
      ? [{ id: 'remove', icon: <ResetIcon />, label: t('metadata.edit.coverMenu.remove'), description: t('metadata.edit.coverMenu.removeDesc'), onSelect: () => askReset('cover') }]
      : []),
  ]
  const changes = Object.keys(patch).length + Object.keys(lockChanges).length

  const failure = save.error ?? reset.error ?? upload.error ?? refresh.error
  const showFailure = failure && !(failure instanceof ApiError && failure.field && failure.status === 400 && failure === save.error)

  return (
    <>
      <aside className="edit-side">
        <div className="side-prov">
          <ProviderStrip matches={entry.matches ?? []} onIdentify={() => setIdentify(true)} onRefresh={() => once(() => refresh.mutateAsync().catch(() => undefined))} refreshing={refresh.isPending} />
          {note && <StatusNote>{note}</StatusNote>}
          {refresh.error instanceof ApiError && refresh.error.status === 409 && <StatusNote kind="error">{t('metadata.noProvider')}</StatusNote>}
        </div>
        <fieldset className="edit-group edit-pics">
          <legend>{t(type === 'series' ? 'metadata.edit.picturesTitle' : 'metadata.edit.coverFileTitle')}</legend>
          <div className="pics">
            <div className="pic-col pic-cover">
              <div className="pic-frame pic-frame-cover">
                <Cover src={entry.cover_url} title={title} />
                <input ref={file} type="file" accept="image/jpeg,image/png,image/webp" hidden onChange={(e) => { const f = e.target.files?.[0]; if (f) once(() => upload.mutateAsync(f).catch(() => undefined)); e.target.value = '' }} />
                <ChangeMenu label={t('metadata.edit.coverChange')} disabled={upload.isPending || reset.isPending} items={coverItems} />
              </div>
              <div className="pic-cap">
                <span className="pic-cap-title">{t('metadata.edit.cover')}</span>
                <Origin origin={entry.origins.cover} providers={entry.search_providers} />
                {result?.cover && run && <FreshMark provider={run.providerName} />}
              </div>
              {upload.error && <p className="error small">{upload.error instanceof ApiError && upload.error.status === 400 ? upload.error.message : errorText(t, upload.error)}</p>}
            </div>
            {type === 'series' ? entry.banner && <BannerSection id={id} title={String(form.title || title)} banner={entry.banner} /> : <FileSection id={id} />}
          </div>
        </fieldset>
      </aside>
      <div className="edit-main">
        {run && (
          <MatchProgress
            key={run.nonce}
            type={type}
            id={id}
            run={run}
            result={result}
            slot={slot}
            onResult={matched}
            onRetry={() => {
              once(() => refresh.mutateAsync().catch(() => undefined))
              setResult(null)
              setRun({ ...run, nonce: run.nonce + 1 })
            }}
          />
        )}
        <form
          id="edit-form"
          className="edit-form"
          noValidate
          onSubmit={(e) => {
            e.preventDefault()
            submit()
          }}
        >
          {GROUPS[type].map((g) => (
            <fieldset key={g.id} className="edit-group">
              <legend>{t(`metadata.edit.group.${g.id}`)}</legend>
              <div className="edit-grid">
                {g.fields.map((d) => (
                  <FieldRow
                    key={d.name}
                    def={d}
                    value={form[d.name]}
                    onChange={(v) => set(d.name, v)}
                    origin={entry.origins[d.name]}
                    providers={entry.search_providers}
                    locked={locked.includes(d.name)}
                    onLock={() => toggle(d.name)}
                    onReset={canReset(d.name) ? () => askReset(d.name) : undefined}
                    resetting={reset.isPending}
                    error={errors[d.name]}
                    fresh={freshOf(d.name)}
                    onSearch={SEARCHABLE[type].includes(d.name) && entry.search_providers.length > 0 ? () => setSearching(d.name) : undefined}
                    roles={entry.roles}
                  />
                ))}
              </div>
            </fieldset>
          ))}
        </form>
        {showFailure && <p className="error" role="alert">{failure instanceof ApiError && failure.status < 500 && failure.status !== 429 ? failure.message : errorText(t, failure)}</p>}
      </div>
      {/* The footer is part of the sheet, rendered in place to share the form's state. */}
      <div className="sheet-foot-slot">
        {dirty && (
          <span className="foot-dirty" role="status">
            <span className="foot-dot" aria-hidden="true" />
            {t('metadata.edit.changes', { count: changes })}
          </span>
        )}
        <button type="button" className="btn" onClick={() => guardRef.current() && onClose()}>
          {t('actions.cancel')}
        </button>
        <button type="button" className="btn primary" onClick={dirty ? submit : onClose} disabled={save.isPending}>
          {save.isPending && <Spinner />}
          {save.isPending ? t('metadata.edit.saving') : dirty ? t('actions.save') : t('metadata.edit.done')}
        </button>
      </div>
      {covers && <CoverPicker type={type} id={id} title={String(form.title || title)} providers={entry.search_providers} onClose={() => setCovers(false)} onPicked={() => setNote(null)} />}
      {searching && (
        <FieldSearchSheet
          type={type}
          id={id}
          field={searching}
          title={String(form.title || title)}
          seriesTitle={entry.series_title}
          number={typeof entry.values.number === 'number' ? entry.values.number : null}
          entry={entry}
          providers={entry.search_providers}
          onClose={() => setSearching(null)}
          onTaken={(e, field, name) => {
            // Stored already: only this field of the form is replaced, other unsaved edits stay.
            sync(e, [field])
            setTaken((x) => ({ ...x, [field]: name }))
            invalidate()
          }}
        />
      )}
      {identify && (
        <IdentifyDialog
          type={type}
          id={id}
          title={String(form.title || title)}
          seriesTitle={entry.series_title}
          number={typeof entry.values.number === 'number' ? entry.values.number : null}
          providers={entry.search_providers}
          onClose={() => setIdentify(false)}
          onCover={() => setNote(null)}
          onUnlocked={(f) => {
            setLocked((l) => l.filter((x) => x !== f))
            setBaseLocked((l) => l.filter((x) => x !== f))
          }}
          onChosen={(c, providerName) => {
            setNote(null)
            setResult(null)
            setRun({ candidate: c, providerName, snapshot: entry, nonce: 0 })
          }}
        />
      )}
    </>
  )
}

/** The file of a volume: its format, what the library wants, a one-off conversion and the state of the last one. */
function FileSection({ id }: { id: number }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const info = useQuery({ queryKey: ['book-file', id], queryFn: () => api<BookFile>('GET', `/books/${id}/conversion`) })
  const convert = useMutation({
    mutationFn: () => api('POST', `/books/${id}/convert`),
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: ['book-file', id] })
      void qc.invalidateQueries({ queryKey: ['conversions'] })
      void qc.invalidateQueries({ queryKey: ['libraries'] })
    },
  })
  const dup = useQuery({ queryKey: ['book-dup', id], queryFn: () => api<{ finding: DupFinding | null; managed: boolean }>('GET', `/books/${id}/duplicate-cover`) })
  const [dupOpen, setDupOpen] = useState(false)
  const f = info.data
  if (!f) return null
  const fmt = (x: string) => (x === 'kepub' ? 'KEPUB' : x.toUpperCase())
  const target = fmt(f.target_format)
  const state = f.job?.status
  const active = state === 'queued' || state === 'running'
  const failed = state === 'failed'
  const managed = f.managed && !!f.target_format
  const keep = f.keep_days < 0 ? t('conversions.book.keepForever') : f.keep_days === 0 ? t('conversions.book.keepNone') : t('conversions.book.hint', { days: f.keep_days })
  return (
    <section className="pic-col cvh-file" aria-labelledby="cvh-file-h">
      <div className="cvh-file-head">
        <h3 id="cvh-file-h">{t('conversions.book.section')}</h3>
        <span className="chip">{t('conversions.book.format', { format: fmt(f.format) })}</span>
      </div>
      {managed && <p className="muted">{t('conversions.book.target', { target })}</p>}
      {failed && (
        <p className="cvh-fail-note" role="status">
          <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
            <path d="M12 3l10 18H2zM12 10v5M12 18v.5" />
          </svg>
          {t('conversions.book.failed')}
        </p>
      )}
      {active && <p className="muted" role="status">{t(state === 'running' ? 'conversions.book.running' : 'conversions.book.queued')}</p>}
      {convert.isError && <p className="error">{errorText(t, convert.error)}</p>}
      {((managed && f.needs_conversion && !active) || f.job) && (
        <div className="cvh-file-actions">
          {managed && f.needs_conversion && !active && (
            <button type="button" className="btn" disabled={convert.isPending} onClick={() => convert.mutate()}>
              {t('conversions.book.convert', { target })}
            </button>
          )}
          {f.job && (
            <Link to={`/conversions?library=${f.library_id}${failed ? '&status=failed' : ''}`} className="btn">
              {t('conversions.book.history')}
            </Link>
          )}
        </div>
      )}
      {managed && (f.needs_conversion || f.job) && <p className="muted small">{keep}</p>}
      {dup.data?.finding && (
        <>
          <p className="cvh-fail-note dc-hint" role="status">
            <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
              <path d="M12 3l10 18H2zM12 10v5M12 18v.5" />
            </svg>
            {t('dupcover.fileHint')}
          </p>
          <div className="cvh-file-actions">
            <button type="button" className="btn" onClick={() => setDupOpen(true)}>
              {f.managed ? t('dupcover.removeOne') : t('dupcover.show')}
            </button>
          </div>
        </>
      )}
      {dupOpen && <DuplicateCoverBookSheet bookId={id} title={f.file_name} keepDays={f.keep_days} managed={f.managed} onClose={() => setDupOpen(false)} />}
    </section>
  )
}
