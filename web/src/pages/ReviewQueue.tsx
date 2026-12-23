import { useInfiniteQuery, useMutation, useQuery, useQueryClient, type InfiniteData } from '@tanstack/react-query'
import { AnimatePresence, motion } from 'motion/react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Navigate, useParams } from 'react-router'
import { api, type Paged } from '../api/client'
import type { Library } from '../api/libraries'
import { atLeast, useAuth } from '../auth'
import { useOnce } from '../components/useOnce'
import { IdentifyDialog } from '../components/metadata/IdentifyDialog'
import { CandidateRow } from '../components/metadata/CandidateDetails'
import { EditSheet } from '../components/metadata/EditSheet'
import { CloseIcon, PencilIcon, SearchIcon } from '../components/icons'
import { Cover } from '../components/shelf/Cover'
import { useLoadMore } from '../components/useLoadMore'
import { base, isScraper, reviewKey, useEntry, type Candidate, type ReviewItem } from '../api/metadata'
import { BackButton } from './BackButton'
import { errorText } from '../lib/errors'

const PAGE = 20
type Pages = InfiniteData<Paged<ReviewItem>, number>
const itemId = (it: ReviewItem) => `${it.target_type}-${it.target_id}`

/** Matches that wait for a decision: the current entry next to the best candidates. Librarians and admins. */
export default function ReviewQueue() {
  const { t } = useTranslation()
  const id = Number(useParams().id)
  const role = useAuth().data?.user?.role
  const allowed = atLeast(role, 'librarian')
  const qc = useQueryClient()
  const libs = useQuery({ queryKey: ['libraries'], queryFn: () => api<Library[]>('GET', '/libraries') })
  const lib = libs.data?.find((l) => l.id === id)
  const [manual, setManual] = useState<ReviewItem | null>(null)
  const [editing, setEditing] = useState<ReviewItem | null>(null)

  const key = [...reviewKey(id), 'items']
  const q = useInfiniteQuery({
    queryKey: key,
    enabled: allowed,
    initialPageParam: 0,
    queryFn: ({ pageParam }) => api<Paged<ReviewItem>>('GET', `/libraries/${id}/metadata/review?limit=${PAGE}&offset=${pageParam}`),
    getNextPageParam: (last, all) => {
      const n = all.reduce((s, p) => s + p.items.length, 0)
      return last.items.length > 0 && n < last.total ? n : undefined
    },
  })
  const items = q.data?.pages.flatMap((p) => p.items) ?? []
  const total = q.data?.pages[0]?.total ?? 0
  const sentinel = useLoadMore(() => void q.fetchNextPage(), !!q.hasNextPage && !q.isFetchingNextPage)

  // Decisions take the entry off the list at once; a failure puts it back.
  const once = useOnce()
  const decide = useMutation({
    mutationFn: ({ item, action, candidate }: { item: ReviewItem; action: 'confirm' | 'reject'; candidate?: Candidate }) =>
      api('POST', `${base(item.target_type, item.target_id)}/metadata/match`, { provider: candidate?.provider ?? '', action, external_id: candidate?.external_id }),
    onMutate: async ({ item }) => {
      await qc.cancelQueries({ queryKey: key })
      const previous = qc.getQueryData<Pages>(key)
      qc.setQueryData<Pages>(key, (d) => d && { ...d, pages: d.pages.map((p) => ({ ...p, total: Math.max(0, p.total - 1), items: p.items.filter((x) => itemId(x) !== itemId(item)) })) })
      return { previous }
    },
    onError: (_e, _v, ctx) => ctx?.previous && qc.setQueryData(key, ctx.previous),
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: [...reviewKey(id), 'count'] })
      void qc.invalidateQueries({ queryKey: ['series'] })
    },
  })

  if (!allowed) return <Navigate to={`/library/${id}`} replace />
  if (libs.data && !lib) return <Navigate to="/library" replace />

  return (
    <div className="page-wide review">
      <div className="page-head">
        <BackButton to={`/library/${id}`} label={lib?.name ?? t('library.title')} />
        <div className="head-text">
          <h1>{t('metadata.review.title')}</h1>
          <span className="meta">{q.isSuccess ? t('metadata.review.count', { count: total }) : ' '}</span>
        </div>
      </div>
      <p className="muted review-intro">{t('metadata.review.intro')}</p>
      {q.isError && <p className="error">{errorText(t, q.error)}</p>}
      {decide.isError && <p className="error" role="alert">{errorText(t, decide.error)}</p>}
      {q.isSuccess && items.length === 0 && !q.hasNextPage && <p className="review-empty">{t('metadata.review.empty')}</p>}
      <ul className="review-list">
        <AnimatePresence initial={false}>
          {items.map((it) => (
            <motion.li
              key={itemId(it)}
              layout="position"
              className="review-item"
              initial={{ opacity: 0 }}
              animate={{ opacity: 1 }}
              exit={{ opacity: 0, transition: { duration: 0.16 } }}
              transition={{ duration: 0.2 }}
            >
              <Item item={it} onDecide={(action, candidate) => { if (!decide.isPending) once(() => decide.mutateAsync({ item: it, action, candidate }).catch(() => undefined)) }} onSearch={() => setManual(it)} onEdit={() => setEditing(it)} busy={decide.isPending} />
            </motion.li>
          ))}
        </AnimatePresence>
      </ul>
      <div ref={sentinel} className="sentinel" aria-hidden="true" />
      {q.isFetchingNextPage && <p className="muted" aria-busy>{t('library.loading')}</p>}
      {manual && <Manual item={manual} onClose={() => setManual(null)} />}
      {editing && <EditSheet type={editing.target_type} id={editing.target_id} title={editing.title} onClose={() => setEditing(null)} />}
    </div>
  )
}

/** Manual search for a queue entry; needs the providers that may search for it. */
function Manual({ item, onClose }: { item: ReviewItem; onClose: () => void }) {
  const entry = useEntry(item.target_type, item.target_id)
  if (!entry.data) return null
  return <IdentifyDialog type={item.target_type} id={item.target_id} title={item.title} seriesTitle={entry.data.series_title} number={typeof entry.data.values.number === 'number' ? entry.data.values.number : null} providers={entry.data.search_providers} onClose={onClose} />
}

function Item({ item, onDecide, onSearch, onEdit, busy }: { item: ReviewItem; onDecide: (a: 'confirm' | 'reject', c?: Candidate) => void; onSearch: () => void; onEdit: () => void; busy: boolean }) {
  const { t } = useTranslation()
  const [top, ...others] = item.candidates
  const [showAll, setShowAll] = useState(false)
  const shown = showAll ? item.candidates : item.candidates.slice(0, 3)
  return (
    <>
      <div className="review-current">
        <div className="review-cover">
          <Cover src={item.cover_url} title={item.title} />
        </div>
        <div className="review-current-text">
          <span className="chip">{t(item.target_type === 'series' ? 'metadata.review.series' : 'metadata.review.book')}</span>
          <h2>{item.title}</h2>
          <span className="meta">{t('metadata.review.best', { percent: Math.round(item.score * 100) })}</span>
          {!!item.local_count && <span className="meta review-local">{t(item.target_type === 'series' ? 'metadata.review.local' : 'metadata.review.localSeries', { count: item.local_count })}</span>}
        </div>
        <div className="review-actions">
          <button type="button" className="btn" onClick={onSearch}>
            <SearchIcon />
            {t('metadata.review.search')}
          </button>
          <button type="button" className="btn" onClick={onEdit}>
            <PencilIcon />
            {t('metadata.review.edit')}
          </button>
          <button type="button" className="btn danger" disabled={busy} onClick={() => onDecide('reject')}>
            <CloseIcon />
            {t('metadata.review.reject')}
          </button>
        </div>
      </div>
      <ol className="review-cands" aria-label={t('metadata.review.candidates')}>
        {shown.map((c, i) => (
          <li key={`${c.provider}:${c.external_id}`}>
            <CandidateRow
              c={c}
              kind={item.target_type}
              targetId={item.target_id}
              best={i === 0 && !!top}
              prefetch={item.target_type === 'series' && i < 3 && !isScraper(c.provider)}
              actions={
                <button type="button" className={i === 0 ? 'btn primary small' : 'btn small'} disabled={busy} onClick={() => onDecide('confirm', c)} aria-label={t('metadata.review.confirmFor', { title: c.title })}>
                  {t(i === 0 ? 'metadata.review.confirm' : 'metadata.review.pick')}
                </button>
              }
              sheetActions={(close) => (
                <button type="button" className="btn primary" disabled={busy} onClick={() => { close(); onDecide('confirm', c) }}>
                  {t(i === 0 ? 'metadata.review.confirm' : 'metadata.review.pick')}
                </button>
              )}
            />
          </li>
        ))}
        {!showAll && others.length > 2 && (
          <li className="cand-more">
            <button type="button" className="link" onClick={() => setShowAll(true)}>
              {t('metadata.review.more', { count: item.candidates.length - shown.length })}
            </button>
          </li>
        )}
      </ol>
    </>
  )
}
