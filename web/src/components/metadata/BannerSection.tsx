import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useRef, useState } from 'react'
import type { TFunction } from 'i18next'
import { useTranslation } from 'react-i18next'
import { api, ApiError, apiForm } from '../../api'
import { base as apiBase, entryKey, providerName, type MetadataEntry, type SeriesBanner } from '../../metadata'
import { errorText } from '../../pages/errors'
import { SearchIcon } from '../icons'
import { Select } from '../Select'
import { BannerPicker } from './BannerPicker'

/** Name of a picture source for the label: "Own picture", "From folder", a provider, "Made from cover". */
function bannerSourceLabel(source: string, t: TFunction) {
  switch (source) {
    case '':
      return t('metadata.edit.banner.source.none')
    case 'upload':
    case 'file':
    case 'generated':
      return t(`metadata.edit.banner.source.${source}`)
    default:
      return providerName(source)
  }
}

/** "Vol. 3" or the title of a volume without a number. */
function volumeLabel(v: SeriesBanner['volumes'][number], t: TFunction) {
  return v.number !== null ? t('metadata.edit.banner.volume', { number: Number.isInteger(v.number) ? v.number : Math.round(v.number * 10) / 10 }) : v.title
}

/**
 * The picture of a series in the editor: what it looks like now and where it comes from, an upload, removing an uploaded
 * picture, and (manga and comics) cutting a picture from the cover of a volume, and choosing one a provider offers. Uploads and choices win over files in the folder,
 * providers and generated pictures.
 */
export function BannerSection({ id, title, banner }: { id: number; title: string; banner: SeriesBanner }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const path = apiBase('series', id)
  const key = entryKey('series', id)
  const file = useRef<HTMLInputElement>(null)
  const first = banner.volumes[0]?.id
  const [picked, setPicked] = useState<string | null>(null)
  const [search, setSearch] = useState(false)
  const volume = picked ?? String(banner.book_id || first || '')

  const done = (e: MetadataEntry) => {
    qc.setQueryData(key, e)
    void qc.invalidateQueries({ queryKey: ['series'] })
    void qc.invalidateQueries({ queryKey: ['library'] })
  }
  const upload = useMutation({
    mutationFn: (f: File) => {
      const form = new FormData()
      form.append('file', f)
      return apiForm<MetadataEntry>('POST', `${path}/banner`, form)
    },
    onSuccess: done,
  })
  const remove = useMutation({ mutationFn: () => api<MetadataEntry>('DELETE', `${path}/banner`), onSuccess: done })
  const generate = useMutation({
    mutationFn: () => api<MetadataEntry>('POST', `${path}/banner/generate`, { book_id: Number(volume) || 0 }),
    onSuccess: (e) => {
      setPicked(null)
      done(e)
    },
  })
  const busy = upload.isPending || remove.isPending || generate.isPending
  const failure = upload.error ?? remove.error ?? generate.error
  const has = banner.version > 0

  const originClass = banner.source === 'upload' ? 'origin-manual' : banner.source === '' || banner.source === 'file' || banner.source === 'generated' ? 'origin-file' : 'origin-provider'

  return (
    <fieldset className="edit-group edit-banner">
      <legend>{t('metadata.edit.banner.title')}</legend>
      <div className="fld wide">
        <div className="fld-head">
          <h4>{t('metadata.edit.banner.current')}</h4>
          <span className={`origin ${originClass}`} data-source={banner.source || 'none'}>
            {bannerSourceLabel(banner.source, t)}
          </span>
        </div>
        <div className="edit-banner-preview">
          {has ? <img src={`/api/v1/series/${id}/banner?v=${banner.version}`} alt={t('metadata.edit.banner.alt')} decoding="async" /> : <span className="muted small">{t('metadata.edit.banner.none')}</span>}
        </div>
      </div>
      <div className="fld wide">
        <div className="fld-head">
          <h4>{t('metadata.edit.banner.change')}</h4>
        </div>
        <div className="edit-cover-buttons">
          <input ref={file} type="file" accept="image/jpeg,image/png,image/webp" hidden onChange={(e) => { const f = e.target.files?.[0]; if (f) upload.mutate(f); e.target.value = '' }} />
          <button type="button" className="btn" disabled={busy} onClick={() => file.current?.click()}>
            {t('metadata.edit.banner.upload')}
          </button>
          <button type="button" className="btn" disabled={busy} onClick={() => setSearch(true)}>
            <SearchIcon />
            <span>{t('metadata.edit.banner.search')}</span>
          </button>
          {banner.source === 'upload' && (
            <button type="button" className="btn" disabled={busy} onClick={() => remove.mutate()}>
              {t('metadata.edit.banner.remove')}
            </button>
          )}
        </div>
        {banner.can_generate && banner.volumes.length > 0 && (
          <div className="edit-banner-gen">
            <Select
              size="form"
              className="edit-banner-vol"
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
        <p className="muted small">{t(banner.writeback ? 'metadata.edit.banner.hintWriteback' : 'metadata.edit.banner.hint')}</p>
        {failure && <p className="error small">{failure instanceof ApiError && failure.status === 400 ? failure.message : errorText(t, failure)}</p>}
      </div>
      {search && <BannerPicker id={id} title={title} onClose={() => setSearch(false)} onChosen={(e) => { setSearch(false); done(e) }} />}
    </fieldset>
  )
}
