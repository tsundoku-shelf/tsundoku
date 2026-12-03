import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useEffect, useRef, useState, type RefObject } from 'react'
import { useTranslation } from 'react-i18next'
import { api, ApiError, apiUpload } from '../../api'
import { base as apiBase, bustCover, entryKey, useEntry, type MetadataEntry, type TargetType } from '../../metadata'
import { errorText } from '../../pages/errors'
import { Sheet } from '../Sheet'
import { Cover } from '../shelf/Cover'
import { FieldRow, Origin } from './FieldRow'
import { applyPatch, diff, GROUPS, toForm, validate, type Form, type FormValue } from './form'
import { IdentifyDialog } from './IdentifyDialog'

/**
 * Edits the metadata of a series or a volume. Edited values become manual and are never replaced by
 * providers; a lock keeps a field fixed even while it is empty. Only librarians and admins get here.
 */
export function EditSheet({ type, id, title, onClose }: { type: TargetType; id: number; title: string; onClose: () => void }) {
  const { t } = useTranslation()
  const entry = useEntry(type, id)
  const guard = useRef<() => boolean>(() => true)
  return (
    <Sheet open title={t(type === 'series' ? 'metadata.edit.titleSeries' : 'metadata.edit.titleBook')} subtitle={title} onClose={() => guard.current() && onClose()}>
      {entry.isPending && <p className="muted" aria-busy>{t('library.loading')}</p>}
      {entry.isError && <p className="error">{errorText(t, entry.error)}</p>}
      {entry.data && <EditForm type={type} id={id} title={title} initial={entry.data} onClose={onClose} guardRef={guard} />}
    </Sheet>
  )
}

function EditForm({ type, id, title, initial, onClose, guardRef }: { type: TargetType; id: number; title: string; initial: MetadataEntry; onClose: () => void; guardRef: RefObject<() => boolean> }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const key = entryKey(type, id)
  const path = apiBase(type, id)
  // The cache entry follows saves and resets while the sheet is open; the form keeps what was typed.
  const cached = qc.getQueryData<MetadataEntry>(key) ?? initial
  const [baseForm, setBase] = useState<Form>(() => toForm(type, initial))
  const [form, setForm] = useState<Form>(() => toForm(type, initial))
  const baseLocked = initial.locked
  const [locked, setLocked] = useState<string[]>(initial.locked)
  const [errors, setErrors] = useState<Record<string, string>>({})
  const [identify, setIdentify] = useState(false)
  const [note, setNote] = useState<string | null>(null)
  const file = useRef<HTMLInputElement>(null)
  const entry = cached

  const patch = diff(type, baseForm, form)
  const lockChanges = Object.fromEntries([...new Set([...locked, ...baseLocked])].filter((f) => locked.includes(f) !== baseLocked.includes(f)).map((f) => [f, locked.includes(f)]))
  const dirty = Object.keys(patch).length > 0 || Object.keys(lockChanges).length > 0

  const invalidate = () => {
    void qc.invalidateQueries({ queryKey: ['series'] })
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

  const submit = () => {
    const found = validate(type, form, t)
    setErrors(found)
    if (Object.keys(found).length > 0) {
      document.getElementById('edit-form')?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()
      return
    }
    save.mutate({ ...patch, ...(Object.keys(lockChanges).length > 0 ? { locked: lockChanges } : {}) })
  }

  // The sheet's own close button and Escape ask before throwing away what was typed.
  useEffect(() => {
    guardRef.current = () => !dirty || window.confirm(t('metadata.edit.discard'))
    return () => {
      guardRef.current = () => true
    }
  })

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
    reset.mutate(field)
  }
  const canReset = (field: string) => ['file', 'nfo', 'manual'].includes(entry.origins[field])

  const failure = save.error ?? reset.error ?? upload.error ?? refresh.error
  const showFailure = failure && !(failure instanceof ApiError && failure.field && failure.status === 400 && failure === save.error)

  return (
    <>
      <div className="sheet-actions">
        <button type="button" className="btn" onClick={() => setIdentify(true)}>
          {t('metadata.edit.identify')}
        </button>
        <button type="button" className="btn" onClick={() => refresh.mutate()} disabled={refresh.isPending}>
          {t('metadata.refresh')}
        </button>
        {note && <span role="status" className="ok small">{note}</span>}
        {refresh.error instanceof ApiError && refresh.error.status === 409 && <span className="error small">{t('metadata.noProvider')}</span>}
      </div>

      <section className="edit-cover" aria-labelledby="edit-cover-h">
        <div className="edit-cover-img">
          <Cover src={entry.cover_url} title={title} />
        </div>
        <div className="edit-cover-text">
          <div className="fld-head">
            <h3 id="edit-cover-h">{t('metadata.edit.cover')}</h3>
            <Origin origin={entry.origins.cover} providers={entry.search_providers} />
          </div>
          <div className="edit-cover-buttons">
            <input ref={file} type="file" accept="image/jpeg,image/png,image/webp" hidden onChange={(e) => { const f = e.target.files?.[0]; if (f) upload.mutate(f); e.target.value = '' }} />
            <button type="button" disabled={upload.isPending} onClick={() => file.current?.click()}>
              {t('metadata.edit.upload')}
            </button>
            <button type="button" className="btn" onClick={() => setIdentify(true)}>
              {t('metadata.edit.coverFromCandidates')}
            </button>
            {entry.origins.cover && entry.origins.cover !== 'file' && (
              <button type="button" className="link" disabled={reset.isPending} onClick={() => askReset('cover')}>
                {t('metadata.edit.resetCover')}
              </button>
            )}
          </div>
          <p className="muted small">{t('metadata.edit.uploadHint')}</p>
          {upload.error && <p className="error small">{upload.error instanceof ApiError && upload.error.status === 400 ? upload.error.message : errorText(t, upload.error)}</p>}
        </div>
      </section>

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
                  roles={entry.roles}
                />
              ))}
            </div>
          </fieldset>
        ))}
      </form>
      {showFailure && <p className="error" role="alert">{failure instanceof ApiError && failure.status < 500 && failure.status !== 429 ? failure.message : errorText(t, failure)}</p>}
      {/* The footer is part of the sheet, rendered in place to share the form's state. */}
      <div className="sheet-foot-slot">
        <button type="button" className="btn" onClick={() => guardRef.current() && onClose()}>
          {t('actions.cancel')}
        </button>
        <button type="button" className="btn primary" onClick={submit} disabled={!dirty || save.isPending}>
          {save.isPending ? t('metadata.edit.saving') : t('actions.save')}
        </button>
      </div>
      {identify && (
        <IdentifyDialog
          type={type}
          id={id}
          title={String(form.title || title)}
          providers={entry.search_providers}
          onClose={() => setIdentify(false)}
          onCover={() => setNote(null)}
        />
      )}
    </>
  )
}
