import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import type { TFunction } from 'i18next'
import { useTranslation } from 'react-i18next'
import { api, ApiError } from '../../api/client'
import { base as apiBase, entryKey, providerName, type MetadataEntry, type SeriesBanner } from '../../api/metadata'
import { errorText } from '../../lib/errors'
import { StatusNote } from '../StatusNote'
import { ChangeMenu } from './ChangeMenu'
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

/**
 * The picture of a series in the editor: a tile with what it looks like now, a "Change" button that opens the picker
 * (which also offers an upload and cutting one from a cover), and where the picture comes from. An uploaded picture can
 * be removed. Uploads and choices win over files in the folder, providers and generated pictures.
 */
export function BannerSection({ id, title, banner }: { id: number; title: string; banner: SeriesBanner }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const path = apiBase('series', id)
  const key = entryKey('series', id)
  const [search, setSearch] = useState(false)

  const done = (e: MetadataEntry) => {
    qc.setQueryData(key, e)
    void qc.invalidateQueries({ queryKey: ['series'] })
    void qc.invalidateQueries({ queryKey: ['library'] })
  }
  const remove = useMutation({ mutationFn: () => api<MetadataEntry>('DELETE', `${path}/banner`), onSuccess: done })
  const has = banner.version > 0
  const originClass = banner.source === 'upload' ? 'origin-manual' : banner.source === '' || banner.source === 'file' || banner.source === 'generated' ? 'origin-file' : 'origin-provider'

  return (
    <div className="pic-col pic-banner">
      <div className="pic-frame pic-frame-banner">
        {has ? <img src={`/api/v1/series/${id}/banner?v=${banner.version}`} alt={t('metadata.edit.banner.alt')} decoding="async" /> : <span className="muted small">{t('metadata.edit.banner.none')}</span>}
        <ChangeMenu label={t('metadata.edit.banner.changeLabel')} disabled={remove.isPending} onClick={() => setSearch(true)} />
      </div>
      <div className="pic-cap">
        <span className="pic-cap-title">{t('metadata.edit.banner.title')}</span>
        <span className={`origin ${originClass}`} data-source={banner.source || 'none'}>
          {bannerSourceLabel(banner.source, t)}
        </span>
        {banner.source === 'upload' && (
          <button type="button" className="link pic-remove" disabled={remove.isPending} onClick={() => remove.mutate()}>
            {t('metadata.edit.banner.remove')}
          </button>
        )}
      </div>
      <p className="muted small pic-hint">{t('metadata.edit.banner.hint')}{banner.writeback ? ` ${t('metadata.edit.banner.hintWriteback')}` : ''}</p>
      {remove.error && <StatusNote kind="error">{remove.error instanceof ApiError && remove.error.status === 400 ? remove.error.message : errorText(t, remove.error)}</StatusNote>}
      {search && <BannerPicker id={id} title={title} banner={banner} onClose={() => setSearch(false)} onChosen={(e) => { setSearch(false); done(e) }} />}
    </div>
  )
}
