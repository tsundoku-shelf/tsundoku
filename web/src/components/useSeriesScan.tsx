import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useRef } from 'react'
import { useTranslation } from 'react-i18next'
import { api, ApiError } from '../api/client'
import type { SeriesScanStatus } from '../api/libraries'
import { errorText } from '../lib/errors'
import { missingVolumesKey, volumesKey } from '../api/requests'
import { Spinner } from './busy'
import { StatusNote } from './StatusNote'

/**
 * The check of one series for new volumes in the file system. Nothing is asked of the server until
 * `start` is called; then its state is polled until the scan is over. `note` says how it goes (null before).
 */
export function useSeriesScan(id: number) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const post = useMutation({ mutationFn: (series: number) => api<SeriesScanStatus>('POST', `/series/${series}/scan`) })
  const { reset } = post
  // The result belongs to the series it was asked for.
  useEffect(() => reset, [id, reset])
  const current = post.variables === id
  const started = current ? post.data : undefined
  const status = useQuery({
    queryKey: ['series-scan', id, post.submittedAt],
    queryFn: () => api<SeriesScanStatus>('GET', `/series/${id}/scan`),
    enabled: started?.running === true,
    initialData: started,
    staleTime: Infinity,
    gcTime: 0,
    refetchInterval: (query) => (query.state.data?.running ? 1_000 : false),
  })
  const scan = started ? (status.data ?? started) : undefined
  // A series that a move emptied is gone: the page then has to notice.
  const gone = status.error instanceof ApiError && status.error.status === 404
  const failed = current && (post.isError || status.isError)
  const running = current && (post.isPending || (!failed && scan?.running === true))
  const over = gone || (scan !== undefined && !scan.running)

  const refreshed = useRef(0)
  useEffect(() => {
    if (!over || refreshed.current === post.submittedAt) return
    refreshed.current = post.submittedAt
    // Everything that lists books, as after changing them by hand.
    for (const key of [['series'], ['book'], ['books'], ['library'], ['libraries'], ['spotlight'], volumesKey(id), missingVolumesKey]) {
      void qc.invalidateQueries({ queryKey: key })
    }
  }, [over, post.submittedAt, id, qc])

  let note = null
  if (failed) {
    note = <StatusNote kind="error">{errorText(t, post.error ?? status.error)}</StatusNote>
  } else if (running) {
    note = (
      <StatusNote kind="busy" icon={<Spinner />}>
        {t(scan?.progress.phase === 'waiting' ? 'seriesScan.waiting' : 'seriesScan.running')}
      </StatusNote>
    )
  } else if (scan?.error) {
    note = <StatusNote kind="error">{t('seriesScan.failed', { error: scan.error })}</StatusNote>
  } else if (scan?.result?.unreadable) {
    note = (
      <StatusNote kind="error">
        {scan.new_volumes > 0 && `${t('seriesScan.found', { count: scan.new_volumes })}. `}
        {t('seriesScan.unreadable', { count: scan.result.unreadable })}
      </StatusNote>
    )
  } else if (scan) {
    note = <StatusNote>{scan.new_volumes > 0 ? t('seriesScan.found', { count: scan.new_volumes }) : t('seriesScan.none')}</StatusNote>
  }
  return { start: () => post.mutate(id), running, note }
}
