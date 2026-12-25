import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api, ApiError, apiForm } from '../../api/client'
import { base as apiBase, entryKey, type MetadataEntry, type SeriesBanner } from '../../api/metadata'
import { errorText } from '../../lib/errors'
import { ImageIcon, UploadIcon } from '../icons'
import { Spinner } from '../busy'
import { Select } from '../Select'
import { StatusNote } from '../StatusNote'
import { volumeLabel } from './volumeLabel'

/**
 * The two ways to a series picture without a provider: upload one, or (manga and comics) cut it from the cover of a
 * volume, picked from a strip of cover thumbnails. "cards" shows two option cards (empty state), "compact" two small
 * buttons with the cover strip expanding below (footer). onDone gets the changed entry.
 */
export function BannerMake({ id, banner, onDone, variant = 'cards' }: { id: number; banner: SeriesBanner; onDone: (e: MetadataEntry) => void; variant?: 'cards' | 'compact' }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const path = apiBase('series', id)
  const file = useRef<HTMLInputElement>(null)
  const [open, setOpen] = useState(false)
  const [broken, setBroken] = useState<Record<number, true>>({})
  const [picked, setPicked] = useState<string | null>(null)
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
  const generate = useMutation({ mutationFn: (book: number) => api<MetadataEntry>('POST', `${path}/banner/generate`, { book_id: book }), onSuccess: done })
  const busy = upload.isPending || generate.isPending
  const failure = upload.error ?? generate.error
  const canGenerate = banner.can_generate && banner.volumes.length > 0
  const compact = variant === 'compact'
  const showStrip = canGenerate && (compact ? open : true)
  const withCover = banner.volumes.filter((v) => !broken[v.id])
  const volume = picked ?? String(banner.book_id || banner.volumes[0]?.id || '')
  const chooser = (
    <input ref={file} type="file" accept="image/jpeg,image/png,image/webp" hidden onChange={(e) => { const f = e.target.files?.[0]; if (f) upload.mutate(f); e.target.value = '' }} />
  )
  const strip = showStrip && (
    <div className="banner-make-strip">
      {withCover.length > 0 ? (
        <ul className="banner-covers" aria-label={t('metadata.edit.banner.volumeLabel')}>
          {withCover.map((v) => {
            const label = volumeLabel(v, t)
            const working = generate.isPending && generate.variables === v.id
            return (
              <li key={v.id}>
                <button type="button" className="banner-cover" disabled={busy} aria-busy={working} aria-label={t('metadata.edit.banner.generateFrom', { volume: label })} onClick={() => generate.mutate(v.id)}>
                  <span className="banner-cover-img">
                    <img src={`/api/v1/books/${v.id}/cover`} alt="" loading="lazy" decoding="async" onError={() => setBroken((b) => ({ ...b, [v.id]: true }))} />
                    {working && <span className="cover-tile-busy"><Spinner /></span>}
                  </span>
                  <span className="banner-cover-no">{v.number !== null ? Number.isInteger(v.number) ? v.number : Math.round(v.number * 10) / 10 : label}</span>
                </button>
              </li>
            )
          })}
        </ul>
      ) : (
        <div className="banner-make-row">
          <Select size="form" className="banner-make-vol" value={volume} onChange={setPicked} disabled={busy} aria-label={t('metadata.edit.banner.volumeLabel')} options={banner.volumes.map((v) => ({ value: String(v.id), label: volumeLabel(v, t) }))} />
          <button type="button" className="btn" disabled={busy || !volume} onClick={() => generate.mutate(Number(volume) || 0)}>
            {t('metadata.edit.banner.generate')}
          </button>
        </div>
      )}
    </div>
  )
  const error = failure && <StatusNote kind="error">{failure instanceof ApiError && failure.status === 400 ? failure.message : errorText(t, failure)}</StatusNote>

  if (compact) {
    return (
      <div className="banner-make compact">
        {chooser}
        <div className={`banner-mini${canGenerate ? '' : ' single'}`}>
          <button type="button" className="banner-opt mini" disabled={busy} onClick={() => file.current?.click()}>
            <span className="banner-opt-icon">{upload.isPending ? <Spinner /> : <UploadIcon size={18} />}</span>
            <span className="banner-opt-title">{t('metadata.edit.banner.ownShort')}</span>
            <span className="banner-opt-desc">{t('metadata.edit.banner.uploadShortDesc')}</span>
          </button>
          {canGenerate && (
            <button type="button" className={`banner-opt mini${open ? ' on' : ''}`} disabled={busy} aria-expanded={open} onClick={() => setOpen((o) => !o)}>
              <span className="banner-opt-icon"><ImageIcon size={18} /></span>
              <span className="banner-opt-title">{t('metadata.edit.banner.coverShort')}</span>
              <span className="banner-opt-desc">{t('metadata.edit.banner.coverShortDesc')}</span>
            </button>
          )}
        </div>
        {strip}
        {error}
      </div>
    )
  }
  return (
    <div className="banner-make">
      {chooser}
      <div className={`banner-opts${canGenerate ? '' : ' single'}`}>
        <button type="button" className="banner-opt" disabled={busy} onClick={() => file.current?.click()}>
          <span className="banner-opt-icon">{upload.isPending ? <Spinner /> : <UploadIcon />}</span>
          <span className="banner-opt-title">{t('metadata.edit.banner.uploadTitle')}</span>
          <span className="banner-opt-desc">{t('metadata.edit.banner.uploadDesc')}</span>
        </button>
        {canGenerate && (
          <div className="banner-opt static">
            <span className="banner-opt-icon"><ImageIcon /></span>
            <span className="banner-opt-title">{t('metadata.edit.banner.coverTitle')}</span>
            <span className="banner-opt-desc">{t('metadata.edit.banner.coverDesc')}</span>
            {strip}
          </div>
        )}
      </div>
      {error}
    </div>
  )
}
