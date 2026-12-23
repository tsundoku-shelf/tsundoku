import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'
import { ApiError } from '../../api/client'
import { errorText } from '../../lib/errors'
import { CloseIcon } from '../icons'
import { Sheet } from '../Sheet'
import { authorsChanged, displayName, mergeAuthors, patchAuthor, removeAlias, type AuthorDetail, type AuthorPatch } from './authors'

function Field({ label, hint, children }: { label: string; hint?: string; children: (id: string) => React.ReactNode }) {
  const id = useId()
  return (
    <div className="fld">
      <div className="fld-head">
        <label htmlFor={id}>{label}</label>
      </div>
      {children(id)}
      {hint && <p className="muted small au-hint">{hint}</p>}
    </div>
  )
}

/** Librarians: name, sort name, dates, website and biography of an author, and their other spellings. A new name makes the
 * old one another spelling; a name that another author has offers to merge the two instead. */
export function AuthorEditSheet({ author, onClose }: { author: AuthorDetail; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const [f, setF] = useState({
    name: author.name,
    sort_name: author.sort_name,
    born: author.born ?? '',
    died: author.died ?? '',
    website: author.website ?? '',
    biography: author.biography ?? '',
  })
  const set = (k: keyof typeof f) => (e: { target: { value: string } }) => setF({ ...f, [k]: e.target.value })
  const [aliases, setAliases] = useState(author.aliases)

  const save = useMutation({
    mutationFn: () => {
      const patch: AuthorPatch = {}
      const was: Record<keyof typeof f, string> = { name: author.name, sort_name: author.sort_name, born: author.born ?? '', died: author.died ?? '', website: author.website ?? '', biography: author.biography ?? '' }
      for (const k of Object.keys(f) as (keyof typeof f)[]) if (f[k].trim() !== was[k]) patch[k] = f[k]
      return patchAuthor(author.id, patch)
    },
    onSuccess: () => {
      authorsChanged(qc)
      onClose()
    },
  })
  const conflict = save.error instanceof ApiError && save.error.code === 'author_exists' ? { id: Number(save.error.data?.author_id), name: String(save.error.data?.name ?? '') } : null
  // Merge into the author that has the name: this one becomes another spelling of them.
  const merge = useMutation({
    mutationFn: () => mergeAuthors(conflict!.id, [author.id]),
    onSuccess: () => {
      authorsChanged(qc)
      onClose()
      navigate(`/author/${conflict!.id}`, { replace: true })
    },
  })
  const drop = useMutation({
    mutationFn: (a: string) => removeAlias(author.id, a),
    onSuccess: (_, a) => {
      setAliases((list) => list.filter((x) => x !== a))
      qc.invalidateQueries({ queryKey: ['author', author.id] })
    },
  })
  const failure = conflict ? merge.error : (save.error ?? drop.error)
  const busy = save.isPending || merge.isPending

  return (
    <Sheet
      open
      title={t('authors.edit.title')}
      subtitle={author.name}
      onClose={onClose}
      footer={
        <>
          <button type="button" className="btn" onClick={onClose}>
            {t('actions.cancel')}
          </button>
          <button type="submit" form="au-edit" className="btn primary" disabled={busy || f.name.trim() === ''}>
            {t('actions.save')}
          </button>
        </>
      }
    >
      <form
        id="au-edit"
        className="sheet-sec au-form"
        onSubmit={(e) => {
          e.preventDefault()
          save.reset()
          save.mutate()
        }}
      >
        <Field label={t('authors.edit.name')} hint={t('authors.edit.nameHint')}>
          {(id) => <input id={id} value={f.name} onChange={set('name')} maxLength={200} autoComplete="off" aria-invalid={!!conflict || undefined} />}
        </Field>
        {conflict && (
          <div className="au-conflict" role="alert">
            <p>{t('authors.edit.exists', { name: displayName(conflict.name) })}</p>
            <button type="button" className="btn primary" disabled={busy} onClick={() => merge.mutate()}>
              {t('authors.edit.mergeInstead', { name: displayName(conflict.name) })}
            </button>
          </div>
        )}
        <Field label={t('authors.edit.sortName')} hint={t('authors.edit.sortNameHint')}>
          {(id) => <input id={id} value={f.sort_name} onChange={set('sort_name')} maxLength={200} autoComplete="off" />}
        </Field>
        <div className="au-two">
          <Field label={t('authors.edit.born')} hint={t('authors.edit.dateHint')}>
            {(id) => <input id={id} value={f.born} onChange={set('born')} maxLength={40} autoComplete="off" />}
          </Field>
          <Field label={t('authors.edit.died')}>{(id) => <input id={id} value={f.died} onChange={set('died')} maxLength={40} autoComplete="off" />}</Field>
        </div>
        <Field label={t('authors.edit.website')}>
          {(id) => <input id={id} type="url" inputMode="url" placeholder="https://" value={f.website} onChange={set('website')} maxLength={500} autoComplete="off" />}
        </Field>
        <Field label={t('authors.edit.biography')}>{(id) => <textarea id={id} rows={6} value={f.biography} onChange={set('biography')} />}</Field>
        {failure && !conflict && (
          <p className="error" role="alert">
            {errorText(t, failure)}
          </p>
        )}
        {conflict && merge.error && (
          <p className="error" role="alert">
            {errorText(t, merge.error)}
          </p>
        )}
      </form>
      <div className="sheet-sec">
        <h3 className="au-sub">{t('authors.edit.aliases')}</h3>
        <p className="muted small au-hint">{t('authors.edit.aliasesNote')}</p>
        {aliases.length === 0 ? (
          <p className="muted small">{t('authors.edit.noAliases')}</p>
        ) : (
          <ul className="au-aliases">
            {aliases.map((a) => (
              <li key={a}>
                <span>{a}</span>
                <button type="button" className="btn icon" disabled={drop.isPending} aria-label={t('authors.edit.removeAlias', { name: a })} title={t('actions.remove')} onClick={() => drop.mutate(a)}>
                  <CloseIcon />
                </button>
              </li>
            ))}
          </ul>
        )}
      </div>
    </Sheet>
  )
}
