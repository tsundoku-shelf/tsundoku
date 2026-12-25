import { useMutation, useQuery } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { api, ApiError } from '../../api/client'
import type { BannerOffer, MetadataEntry, SeriesBanner } from '../../api/metadata'
import { errorText } from '../../lib/errors'
import { providerText } from '../../lib/providerErrors'
import { Spinner } from '../busy'
import { ImageIcon, SearchIcon } from '../icons'
import { Sheet } from '../Sheet'
import { useOnce } from '../useOnce'
import { StatusNote } from '../StatusNote'
import { BannerMake } from './BannerMake'

/**
 * Pick the series picture from what the providers offer (AniList, Kitsu): wide thumbnails with provider, size and the
 * title of the entry they belong to. The search starts with the title of the series; the text can be changed to look for
 * another entry. A click stores the picture like an upload.
 */
export function BannerPicker({ id, title, banner, onClose, onChosen }: { id: number; title: string; banner: SeriesBanner; onClose: () => void; onChosen: (entry: MetadataEntry) => void }) {
  const { t } = useTranslation()
  const once = useOnce()
  const [text, setText] = useState(title)
  // null: the title of the series (what the server uses without q).
  const [submitted, setSubmitted] = useState<string | null>(null)
  const [broken, setBroken] = useState<Record<string, true>>({})
  const offers = useQuery({
    queryKey: ['series', id, 'banner-offers', submitted],
    queryFn: () => api<{ items: BannerOffer[] }>('GET', `/series/${id}/banner/candidates${submitted ? `?q=${encodeURIComponent(submitted)}` : ''}`),
    // The offers are only valid for a while on the server; never reuse an old answer.
    staleTime: 0,
    gcTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
  })
  const choose = useMutation({
    mutationFn: (o: BannerOffer) => api<MetadataEntry>('POST', `/series/${id}/banner/choose`, { provider: o.provider, token: o.token }),
    onSuccess: onChosen,
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    const q = text.trim()
    if (q) {
      setBroken({})
      setSubmitted(q)
    }
  }
  const items = (offers.data?.items ?? []).filter((o) => !broken[o.token])
  const searching = offers.isFetching
  const chooseFailure = choose.error
  const empty = !searching && !offers.error && items.length === 0
  const failed = !searching && !!offers.error
  const fills = empty || failed
  const failStatus = offers.error instanceof ApiError ? offers.error.status : 0
  // 503: providers busy or unreachable; 502: a provider reported an error; anything else (network, 500, proxy timeout): generic.
  const failKind = failStatus === 503 ? { title: 'failedTitle', text: 'failed' } : failStatus === 502 ? { title: 'failedProviderTitle', text: 'failedProvider' } : { title: 'failedOtherTitle', text: 'failedOther' }
  // The technical cause in small print: the provider's own message for 502/503, else the status (and message) or the network error.
  const err = offers.error
  const detail = !err ? ''
    : err instanceof ApiError
      ? failStatus === 502 || failStatus === 503
        ? err.message.replace(/^[^:]*(busy or unreachable, try again later|failed):\s*/i, '')
        : err.message && err.message !== `HTTP ${failStatus}` ? `HTTP ${failStatus}: ${err.message}` : `HTTP ${failStatus}`
      : err.message

  // What the provider did, if the server says so; it replaces the general text.
  const providerFailure = err instanceof ApiError ? providerText(t, err.code, String(err.data?.provider ?? ''), err.retryAfter) : null

  return (
    <Sheet open title={t('metadata.edit.banner.pick.title')} subtitle={title} onClose={onClose} stacked className="banner-picker" footer={fills ? undefined : <div className="banner-pick-foot"><p className="muted small">{t('metadata.edit.banner.pick.footer')}</p><BannerMake id={id} banner={banner} onDone={onChosen} variant="compact" /></div>}>
      <p className="muted small">{t(banner.can_generate ? 'metadata.edit.banner.pick.introCover' : 'metadata.edit.banner.pick.introBook')}</p>
      <form className="identify-search" onSubmit={submit}>
        <input value={text} onChange={(e) => setText(e.target.value)} aria-label={t('metadata.edit.banner.pick.query')} placeholder={t('metadata.edit.banner.pick.placeholder')} enterKeyHint="search" />
        <button type="submit" className="btn primary" disabled={!text.trim() || searching}>
          {searching ? <Spinner /> : <SearchIcon />}
          <span>{t('metadata.identify.search')}</span>
        </button>
      </form>
      <div className={`banner-fill${fills ? ' centered' : ''}`}>
        {searching && (
          <div role="status" aria-live="polite">
            <p className="muted small banner-pick-wait"><Spinner /> {t('metadata.edit.banner.pick.searching')}</p>
            <ul className="banner-grid" aria-hidden="true">
              {[0, 1, 2, 3].map((i) => (
                <li key={i} className="banner-skel"><span className="banner-skel-img" /><span className="banner-skel-line" /></li>
              ))}
            </ul>
          </div>
        )}
        {!searching && offers.error && (
          <div className="banner-empty">
            <div className="banner-state" role="alert">
              <span className="banner-state-icon"><ImageIcon /></span>
              <h3>{t(`metadata.edit.banner.pick.${failKind.title}`)}</h3>
              <p className="muted small">{failStatus === 400 && offers.error instanceof ApiError ? offers.error.message : providerFailure ?? t(`metadata.edit.banner.pick.${failKind.text}`)}</p>
              {detail && failStatus !== 400 && <p className="banner-state-detail muted">{detail}</p>}
              <button type="button" className="btn" onClick={() => void offers.refetch()}>{t('loadError.retry')}</button>
            </div>
            <BannerMake id={id} banner={banner} onDone={onChosen} />
          </div>
        )}
        {empty && (
          <div className="banner-empty">
            <div className="banner-state" role="status">
              <span className="banner-state-icon"><ImageIcon /></span>
              <h3>{t('metadata.edit.banner.pick.noneTitle')}</h3>
              <p className="muted small">{t('metadata.edit.banner.pick.noneHint')}</p>
            </div>
            <BannerMake id={id} banner={banner} onDone={onChosen} />
          </div>
        )}
      </div>
      {chooseFailure && <StatusNote kind="error">{chooseFailure instanceof ApiError && chooseFailure.status === 400 ? chooseFailure.message : errorText(t, chooseFailure)}</StatusNote>}
      {!searching && items.length > 0 && (
        <ul className="banner-grid">
          {items.map((o) => {
            const label = `${o.provider_name}, ${o.width}×${o.height}`
            return (
              <li key={o.token}>
                <button type="button" className="banner-tile" disabled={choose.isPending} onClick={() => { if (!choose.isPending) once(() => choose.mutateAsync(o).catch(() => undefined)) }} aria-label={t('metadata.edit.banner.pick.use', { label, title: o.title })}>
                  <span className="banner-tile-img">
                    <img src={o.url} alt="" loading="lazy" decoding="async" onError={() => setBroken((b) => ({ ...b, [o.token]: true }))} />
                    {choose.isPending && choose.variables?.token === o.token && <span className="cover-tile-busy"><Spinner /></span>}
                  </span>
                  <span className="banner-tile-meta">
                    <span className="banner-tile-src">{o.provider_name}</span>
                    {o.matched && <span className="origin origin-provider">{t('metadata.edit.banner.pick.matched')}</span>}
                    <span className="banner-tile-size">{o.width}×{o.height}</span>
                  </span>
                  <span className="banner-tile-title">{o.title}</span>
                </button>
              </li>
            )
          })}
        </ul>
      )}
    </Sheet>
  )
}
