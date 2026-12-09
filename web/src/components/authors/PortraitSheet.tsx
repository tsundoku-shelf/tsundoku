import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { errorText } from '../../pages/errors'
import { ConfirmButton } from '../ConfirmButton'
import { UploadIcon } from '../icons'
import { Sheet } from '../Sheet'
import { Monogram } from './Monogram'
import { PORTRAIT_MAX_BYTES, PORTRAIT_TYPES, displayName, refetchPortrait, removePortrait, uploadPortrait, type AuthorDetail } from './authors'

/** Librarians: upload, remove or look up the portrait of an author again. An upload is never replaced by a lookup; a removed
 * portrait is not looked up again until "Look up again". */
export function PortraitSheet({ author, onClose }: { author: AuthorDetail; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const input = useRef<HTMLInputElement>(null)
  const [problem, setProblem] = useState<string | null>(null)
  const [notice, setNotice] = useState<string | null>(null)
  const done = () => {
    qc.invalidateQueries({ queryKey: ['author', author.id] })
    qc.invalidateQueries({ queryKey: ['library'] })
  }
  const upload = useMutation({ mutationFn: (f: File) => uploadPortrait(author.id, f), onSuccess: () => (setNotice(null), done()) })
  const remove = useMutation({ mutationFn: () => removePortrait(author.id), onSuccess: () => (setNotice(null), done()) })
  const again = useMutation({
    mutationFn: () => refetchPortrait(author.id),
    onSuccess: (st) => {
      setNotice(st.portrait_url ? null : t('authors.portrait.none'))
      done()
    },
  })
  const busy = upload.isPending || remove.isPending || again.isPending
  const take = (f: File | undefined) => {
    if (!f) return
    setNotice(null)
    if (!PORTRAIT_TYPES.includes(f.type)) return setProblem(t('authors.portrait.errorType'))
    if (f.size > PORTRAIT_MAX_BYTES) return setProblem(t('authors.portrait.errorSize'))
    setProblem(null)
    upload.mutate(f)
  }
  const failure = upload.error ?? remove.error ?? again.error
  const source = author.portrait_url ? t(`authors.portrait.source.${author.portrait_source}`, { defaultValue: author.portrait_source }) : ''
  return (
    <Sheet open title={t('authors.portrait.title')} subtitle={displayName(author.name)} onClose={onClose}>
      <div className="sheet-sec">
        <div className="au-pp">
          <Monogram name={author.name} portrait={author.portrait_url} />
          <div className="au-pp-text">
            <b>{author.portrait_url ? t('authors.portrait.current') : t('authors.portrait.empty')}</b>
            {source && <span className="muted small">{t('authors.portrait.from', { source })}</span>}
          </div>
        </div>
        <div className="au-pp-actions">
          <button type="button" className="btn primary" disabled={busy} onClick={() => input.current?.click()}>
            <UploadIcon size={16} />
            {t('authors.portrait.upload')}
          </button>
          <input
            ref={input}
            type="file"
            hidden
            accept={PORTRAIT_TYPES.join(',')}
            onChange={(e) => {
              take(e.target.files?.[0])
              e.target.value = ''
            }}
          />
          <button type="button" className="btn" disabled={busy || author.portrait_source === 'upload' || author.portrait_source === 'local'} onClick={() => again.mutate()}>
            {t('authors.portrait.refetch')}
          </button>
          {author.portrait_url && <ConfirmButton label={t('authors.portrait.remove')} question={t('authors.portrait.removeAsk')} disabled={busy} onConfirm={() => remove.mutate()} />}
        </div>
        <p className="muted au-pp-note">{t('authors.portrait.note')}</p>
        {(problem || failure) && (
          <p className="error" role="alert">
            {problem ?? errorText(t, failure)}
          </p>
        )}
        {notice && <p className="muted au-pp-note" role="status">{notice}</p>}
        {(busy) && <p className="muted au-pp-note" aria-busy>{t('library.loading')}</p>}
      </div>
    </Sheet>
  )
}
