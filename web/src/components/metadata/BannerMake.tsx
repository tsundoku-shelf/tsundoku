import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api, ApiError, apiForm } from '../../api'
import { base as apiBase, entryKey, type MetadataEntry, type SeriesBanner } from '../../metadata'
import { errorText } from '../../pages/errors'
import { UploadIcon } from '../icons'
import { Select } from '../Select'
import { volumeLabel } from './volumeLabel'

/**
 * The two ways to a series picture without a provider: upload one, or (manga and comics) cut it from the cover of a
 * volume. Used in the picture picker, where providers often have nothing; onDone gets the changed entry.
 */
export function BannerMake({ id, banner, onDone }: { id: number; banner: SeriesBanner; onDone: (e: MetadataEntry) => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const path = apiBase('series', id)
  const file = useRef<HTMLInputElement>(null)
  const [picked, setPicked] = useState<string | null>(null)
  const volume = picked ?? String(banner.book_id || banner.volumes[0]?.id || '')
  const done = (e: MetadataEntry) => {
    qc.setQueryData(entryKey('series', id), e)
    void qc.invalidateQueries({ queryKey: ['series'] })
    void qc.invalidateQueries({ queryKey: ['library'] })
    onDone(e)
  }
  const upload = useMutation({
    mutationFn: (f: File) => {
      const form = new FormData()
      form.append('file', f)
      return apiForm<MetadataEntry>('POST', `${path}/banner`, form)
    },
    onSuccess: done,
  })
  const generate = useMutation({ mutationFn: () => api<MetadataEntry>('POST', `${path}/banner/generate`, { book_id: Number(volume) || 0 }), onSuccess: done })
  const busy = upload.isPending || generate.isPending
  const failure = upload.error ?? generate.error
  return (
    <div className="banner-make">
      <div className="banner-make-row">
        <input ref={file} type="file" accept="image/jpeg,image/png,image/webp" hidden onChange={(e) => { const f = e.target.files?.[0]; if (f) upload.mutate(f); e.target.value = '' }} />
        <button type="button" className="btn" disabled={busy} onClick={() => file.current?.click()}>
          <UploadIcon size={16} />
          <span>{t('metadata.edit.banner.upload')}</span>
        </button>
      </div>
      {banner.can_generate && banner.volumes.length > 0 && (
        <div className="banner-make-row">
          <Select
            size="form"
            className="banner-make-vol"
            value={volume}
            onChange={setPicked}
            disabled={busy}
            aria-label={t('metadata.edit.banner.volumeLabel')}
            options={banner.volumes.map((v) => ({ value: String(v.id), label: volumeLabel(v, t) }))}
          />
          <button type="button" className="btn" disabled={busy || !volume} onClick={() => generate.mutate()}>
            {t('metadata.edit.banner.generate')}
          </button>
        </div>
      )}
      {failure && <p className="error small" role="alert">{failure instanceof ApiError && failure.status === 400 ? failure.message : errorText(t, failure)}</p>}
    </div>
  )
}
