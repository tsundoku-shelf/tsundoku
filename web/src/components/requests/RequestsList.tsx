import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '../../api/client'
import { errorText } from '../../lib/errors'
import { requestsKey, requestsRefetchInterval, type RequestFilter, type RequestList } from '../../api/requests'
import { segStyle } from '../seg'
import { Svg } from './icons'
import { PATH } from './paths'
import { RequestRow } from './RequestRow'
import { ClearSheet } from './RequestSheets'

export function RequestsList({ staff, admin }: { staff: boolean; admin: boolean }) {
  const { t } = useTranslation()
  const [filter, setFilter] = useState<RequestFilter>('open')
  const [clearing, setClearing] = useState(false)
  const q = useQuery({
    queryKey: [...requestsKey, filter],
    queryFn: () => api<RequestList>('GET', `/requests?filter=${filter}`),
    refetchInterval: (query) => requestsRefetchInterval(query.state.data),
  })
  const counts = q.data?.counts
  const tabs: RequestFilter[] = staff ? ['open', 'pending', 'done', 'failed'] : ['open', 'done', 'failed']
  return (
    <section className="req-list" aria-label={t('req.title')}>
      <div className="seg req-tabs" style={segStyle(tabs.length, tabs.indexOf(filter))} role="group" aria-label={t('req.filter')}>
        {tabs.map((f) => (
          <button key={f} type="button" aria-pressed={filter === f} onClick={() => setFilter(f)}>
            <span className="req-tab-label">{t(`req.tab.${f}`)}</span>
            {counts && counts[f] > 0 && <span className={f === 'pending' || f === 'failed' ? 'count' : 'n'}>{counts[f]}</span>}
          </button>
        ))}
      </div>
      {q.isError && <p className="error">{errorText(t, q.error)}</p>}
      {filter === 'done' && q.data && q.data.items.length > 0 && (
        <div className="req-toolbar">
          <button type="button" className="btn" onClick={() => setClearing(true)}>
            <Svg d={PATH.trash} />
            {t('req.action.clearFinished')}
          </button>
        </div>
      )}
      {clearing && q.data && <ClearSheet count={counts?.done ?? q.data.items.length} staff={staff} onClose={() => setClearing(false)} />}
      {q.data && q.data.items.length === 0 && (
        <div className="req-empty">
          <strong>{t(`req.empty.${filter}`)}</strong>
          <span className="muted">{t('req.empty.hint')}</span>
        </div>
      )}
      <ul className="req-rows">
        {q.data?.items.map((r) => (
          <li key={r.id}>
            <RequestRow item={r} staff={staff} admin={admin} />
          </li>
        ))}
      </ul>
    </section>
  )
}
