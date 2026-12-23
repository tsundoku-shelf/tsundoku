import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { memo, useCallback, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { api } from '../api'
import { Notice } from '../components/Notice'
import { Searching } from '../components/Searching'
import { Select } from '../components/Select'
import { Sheet } from '../components/Sheet'
import { Summary } from '../components/Summary'
import { Cover } from '../components/shelf/Cover'
import { formatRelease, missingVolumesKey, requestsKey, watchedKey, type CreateSeriesResult, type Hit, type SeriesPreview, type SeriesVolume } from '../requests'
import { errorText } from '../lib/errors'

/** Most volumes of one request (the server's limit). */
const MAX = 200
/** Up to this many released volumes all are selected at the start. */
const PRESELECT = 50
/** Most volumes a series may be given by hand. */
const MAX_TOTAL = 1000
const LANGUAGES = ['de', 'en', 'fr', 'es', 'it', 'ja', 'nl', 'pt', 'ru', 'pl']

const selectable = (v: SeriesVolume) => v.released && !v.extra

/**
 * A series found by the search: what the providers know about it, its volumes to choose from, and the button that
 * creates the series and requests them. Choices left untouched (null) follow the answer of the server.
 */
export function SeriesRequestSheet({ hit, onClose }: { hit: Hit; onClose: () => void }) {
  const { t, i18n } = useTranslation()
  const qc = useQueryClient()
  const lang = i18n.language.slice(0, 2)
  const refs = hit.refs.map((r) => `&ref=${encodeURIComponent(`${r.provider}:${r.id}`)}`).join('')
  const q = useQuery({
    queryKey: ['requests', 'series-preview', hit.media_type, refs, lang],
    queryFn: () => api<SeriesPreview>('GET', `/requests/series?type=${hit.media_type}${refs}&lang=${lang}`),
    // Asked again on the next opening (the series may be there by then), but not under the hands of the person.
    staleTime: Infinity,
    gcTime: 0,
    retry: false,
  })
  const preview = q.data

  const [picked, setPicked] = useState<ReadonlySet<number> | null>(null)
  const [total, setTotal] = useState('')
  const [library, setLibrary] = useState<number | null>(null)
  const [language, setLanguage] = useState<string | null>(null)
  const [watch, setWatch] = useState(true)

  // Without any list the number of volumes is asked for, and the rows come from it.
  const byHand = !!preview && preview.total === null && preview.volumes.length === 0
  const count = Number.isInteger(Number(total)) && Number(total) >= 1 && Number(total) <= MAX_TOTAL ? Number(total) : null
  const volumes = useMemo<SeriesVolume[]>(() => {
    if (!preview) return []
    if (!byHand) return preview.volumes
    return Array.from({ length: count ?? 0 }, (_, i) => ({ number: i + 1, title: '', author: '', date: '', released: true, extra: false }))
  }, [preview, byHand, count])
  const open = useMemo(() => volumes.filter(selectable).map((v) => v.number), [volumes])
  const defaults = useMemo<ReadonlySet<number>>(() => new Set(open.length <= PRESELECT ? open : []), [open])
  const selected = picked ?? defaults
  const toggle = useCallback(
    (n: number) =>
      setPicked((old) => {
        const next = new Set(old ?? defaults)
        if (!next.delete(n)) next.add(n)
        return next
      }),
    [defaults],
  )

  const create = useMutation({
    mutationFn: (body: object) => api<CreateSeriesResult>('POST', '/requests/series', body),
    onSuccess: () => {
      for (const queryKey of [requestsKey, ['requests', 'search'], watchedKey, missingVolumesKey, ['library'], ['libraries'], ['series']]) void qc.invalidateQueries({ queryKey })
    },
  })

  const chosenLibrary = library ?? preview?.library_id ?? null
  const chosenLanguage = language ?? preview?.language ?? ''
  const canWatch = !!preview && preview.can_watch && preview.status !== 'ended'
  const staff = !!preview && preview.can_watch && preview.request_status === 'approved'
  const amount = selected.size
  const blocked = chosenLibrary === null || amount > MAX || (amount === 0 && !staff) || (byHand && count === null) || create.isPending

  const submit = () => {
    if (!preview || blocked) return
    create.mutate({
      media_type: hit.media_type,
      refs: hit.refs,
      library_id: chosenLibrary,
      lang,
      language: chosenLanguage,
      total: byHand ? count : null,
      numbers: [...selected].sort((a, b) => a - b),
      watch: canWatch && watch,
    })
  }

  const form = !!preview && !preview.series_id && !create.isSuccess
  const langName = (code: string) => t(`req.releases.lang.${code}`, { defaultValue: code.toUpperCase() })
  const languages = chosenLanguage && !LANGUAGES.includes(chosenLanguage) ? [chosenLanguage, ...LANGUAGES] : LANGUAGES
  const row = (v: SeriesVolume) => (
    <VolumeRow key={v.number} volume={v} checked={selected.has(v.number)} lang={i18n.language} onToggle={toggle} />
  )
  const extras = volumes.filter((v) => v.extra)

  return (
    <Sheet
      open
      title={preview?.title || hit.title}
      onClose={onClose}
      footer={
        form ? (
          <button type="button" className="btn primary req-series-submit" disabled={blocked} onClick={submit}>
            {amount === 0 ? t('req.series.createOnly') : t('req.series.create', { count: amount })}
          </button>
        ) : undefined
      }
    >
      {q.isPending && (
        <section className="sheet-sec">
          <Searching label={t('req.series.loading')} shape="hit" rows={4} />
        </section>
      )}
      {q.isError && (
        <Notice
          icon="offline"
          alert
          title={t('req.notice.errorTitle')}
          actions={
            <button type="button" className="btn" onClick={() => void q.refetch()}>
              {t('loadError.retry')}
            </button>
          }
        >
          {errorText(t, q.error)}
        </Notice>
      )}
      {preview && create.isSuccess && <Done result={create.data} pending={preview.request_status === 'pending'} onClose={onClose} />}
      {preview && !create.isSuccess && (
        <>
          <section className="sheet-sec">
            <div className="req-sheet-top">
              <span className="thumb req-hit-cover">
                <Cover src={preview.cover || hit.cover} title={preview.title} placeholder />
              </span>
              <div className="req-series-title">
                {preview.author && <strong>{preview.author}</strong>}
                <span className="req-meta">{[t(`kinds.${preview.media_type}`), preview.year || null, preview.total ? t('req.group.volumes', { count: preview.total }) : null].filter(Boolean).join(' · ')}</span>
                {preview.status && <span className="chip accent">{t(`metadata.edit.option.status.${preview.status}`)}</span>}
                {preview.sources.length > 0 && <span className="req-meta small">{preview.sources.map((s) => s.name).join(', ')}</span>}
              </div>
            </div>
            {preview.summary && <Summary className="req-desc" text={preview.summary} lines={3} />}
            {preview.failed.length > 0 && <p className="muted small">{t('req.series.failed', { names: preview.failed.join(', ') })}</p>}
          </section>
          {preview.series_id ? (
            <Notice
              title={t('req.series.exists')}
              actions={
                <Link to={`/series/${preview.series_id}`} className="btn primary">
                  {t('req.series.open')}
                </Link>
              }
            />
          ) : (
            <>
              <section className="sheet-sec" aria-label={t('req.series.volumes')}>
                {byHand && (
                  <label className="req-series-field">
                    {t('req.series.total')}
                    <input
                      type="number"
                      className="req-series-total"
                      inputMode="numeric"
                      min={1}
                      max={MAX_TOTAL}
                      value={total}
                      onChange={(e) => {
                        setTotal(e.target.value)
                        setPicked(null)
                      }}
                    />
                  </label>
                )}
                {!byHand && volumes.length === 0 && <p className="muted small">{t('req.series.noVolumes')}</p>}
                {volumes.length > 0 && (
                  <>
                    <div className="req-vols-bar">
                      <button type="button" className="btn" onClick={() => setPicked(new Set(open.slice(0, MAX)))}>
                        {t('req.series.all')}
                      </button>
                      <button type="button" className="btn" onClick={() => setPicked(new Set())}>
                        {t('req.series.none')}
                      </button>
                      <span className="req-vols-count" role="status">
                        {t('req.series.selected', { count: amount })}
                      </span>
                    </div>
                    {amount > MAX ? (
                      <p className="error small" role="alert">
                        {t('req.series.tooMany', { max: MAX })}
                      </p>
                    ) : open.length > MAX ? (
                      <p className="muted small">{t('req.series.allCapped', { max: MAX })}</p>
                    ) : (
                      open.length > PRESELECT && amount === 0 && <p className="muted small">{t('req.series.pickHint')}</p>
                    )}
                    <ul className="req-vols">{volumes.filter((v) => !v.extra).map(row)}</ul>
                    {extras.length > 0 && (
                      <details className="req-rel-rejected">
                        <summary>
                          <svg className="req-rel-chev" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                            <path d="m9 6 6 6-6 6" />
                          </svg>
                          {t('req.extras.head', { count: extras.length })}
                        </summary>
                        <ul className="req-vols">{extras.map(row)}</ul>
                      </details>
                    )}
                  </>
                )}
              </section>
              <section className="sheet-sec">
                {preview.libraries.length === 0 && (
                  <Notice inline icon="warn" title={t('req.series.noLibraryTitle')}>
                    {t('req.series.noLibrary')}
                  </Notice>
                )}
                <div className="req-series-fields">
                  {preview.libraries.length > 1 && (
                    <div className="req-series-field">
                      <span id="req-series-library">{t('req.series.library')}</span>
                      <Select
                        size="form"
                        aria-labelledby="req-series-library"
                        value={chosenLibrary === null ? '' : String(chosenLibrary)}
                        onChange={(v) => setLibrary(v ? Number(v) : null)}
                        options={[...(chosenLibrary === null ? [{ value: '', label: t('req.series.chooseLibrary') }] : []), ...preview.libraries.map((l) => ({ value: String(l.id), label: l.name }))]}
                      />
                    </div>
                  )}
                  <div className="req-series-field">
                    <span id="req-series-language">{t('req.series.language')}</span>
                    <Select
                      size="form"
                      aria-labelledby="req-series-language"
                      value={chosenLanguage}
                      onChange={setLanguage}
                      options={[...languages.map((code) => ({ value: code, label: langName(code) })), { value: '', label: t('req.series.any') }]}
                    />
                  </div>
                </div>
                {canWatch && (
                  <div className="req-series-watch">
                    <span>
                      <span id="req-series-watch">{t('req.watch.label')}</span>
                      <small id="req-series-watch-hint" className="muted">
                        {t('req.watch.hint')}
                      </small>
                    </span>
                    <button type="button" className="switch" role="switch" aria-checked={watch} aria-labelledby="req-series-watch" aria-describedby="req-series-watch-hint" onClick={() => setWatch(!watch)} />
                  </div>
                )}
                {preview.request_status === 'pending' && <p className="muted small">{t('req.series.pending')}</p>}
                {create.isError && (
                  <p className="error" role="alert">
                    {errorText(t, create.error)}
                  </p>
                )}
              </section>
            </>
          )}
        </>
      )}
    </Sheet>
  )
}

/** One volume with its checkbox. Memoized: a series can have hundreds. */
const VolumeRow = memo(function VolumeRow({ volume: v, checked, lang, onToggle }: { volume: SeriesVolume; checked: boolean; lang: string; onToggle: (n: number) => void }) {
  const { t } = useTranslation()
  const number = new Intl.NumberFormat(lang).format(v.number)
  const date = formatRelease(v.date, lang)
  // Announced volumes cannot be requested yet; their date says why.
  const note = v.released ? date : date ? t('req.vol.out', { date }) : t('req.vol.announced')
  return (
    <li>
      <label className={`req-vol${v.released ? '' : ' off'}`}>
        <input type="checkbox" className="chk" checked={checked} disabled={!v.released} onChange={() => onToggle(v.number)} aria-label={[t('req.volume', { n: number }), v.title, note].filter(Boolean).join(', ')} />
        <span className="req-vol-no">{number}</span>
        <span className="req-vol-title">{v.title}</span>
        <span className="req-vol-date">{note}</span>
      </label>
    </li>
  )
})

function Done({ result, pending, onClose }: { result: CreateSeriesResult; pending: boolean; onClose: () => void }) {
  const { t } = useTranslation()
  const text = [
    result.requested > 0 ? t(pending ? 'req.series.requestedPending' : 'req.series.requested', { count: result.requested }) : t('req.series.createdPlain'),
    result.existing > 0 ? t('req.series.existing', { count: result.existing }) : '',
    result.skipped.length > 0 ? t('req.series.skipped', { numbers: result.skipped.join(', ') }) : '',
  ]
    .filter(Boolean)
    .join(' ')
  return (
    <Notice
      title={t(result.created ? 'req.series.createdTitle' : 'req.series.updatedTitle')}
      actions={
        <>
          <Link to={`/series/${result.series_id}`} className="btn primary">
            {t('req.series.open')}
          </Link>
          <button type="button" className="btn" onClick={onClose}>
            {t('req.series.more')}
          </button>
        </>
      }
    >
      {text}
    </Notice>
  )
}
