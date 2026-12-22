import type { VolumesStatus } from './requests.ts'
import type { VolumesEdit } from './volumes.ts'

// The volume picker of the series sheet: which numbers a book can take.

export type OfferKind = 'current' | 'missing' | 'extra' | 'requested' | 'announced' | 'hidden' | 'next'

export type Offer = { number: number; kind: OfferKind; title?: string; date?: string }

/**
 * Every free volume of a series, ascending: gaps, extras, requested, announced and hidden volumes and the next
 * number. `own` is the number of the book in this series, if it has one. Without `edit` (the volume list of
 * staff could not be loaded) only what the status reports is offered.
 */
export function volumeOffers(status: VolumesStatus, edit: VolumesEdit | undefined, own: number | null): { offers: Offer[]; occupied: Set<number> } {
  const occupied = new Set(status.owned)
  if (own !== null) occupied.delete(own)

  const rows = edit?.rows ?? []
  const rowOf = new Map(rows.map((r) => [r.number, r]))
  const unlisted = new Map((edit?.unlisted ?? []).map((u) => [u.number, u]))
  const title = (n: number) => {
    const row = rowOf.get(n)
    return row?.manual.title || row?.provider.title || unlisted.get(n)?.title || status.titles?.[String(n)] || undefined
  }
  const date = (n: number) => {
    const row = rowOf.get(n)
    return row?.manual.release_date || row?.provider.release_date || status.announced.find((a) => a.number === n)?.date || undefined
  }

  const offers = new Map<number, Offer>()
  // The first kind a number is added with wins.
  const add = (number: number, kind: OfferKind) => {
    if (occupied.has(number) || offers.has(number)) return
    offers.set(number, { number, kind, title: title(number), date: kind === 'announced' ? date(number) : undefined })
  }

  if (own !== null) add(own, 'current')
  for (const r of rows) if (r.hidden) add(r.number, 'hidden')
  for (const r of status.requested) add(r.number, 'requested')
  if (edit) {
    // A row without status that is not hidden has hand values only, outside the plan.
    for (const r of rows) if (r.status === 'extra' || (r.status === '' && !r.hidden)) add(r.number, 'extra')
    for (const n of unlisted.keys()) add(n, 'extra')
    for (const r of rows) if (r.status === 'announced') add(r.number, 'announced')
    for (const r of rows) if (r.status === 'missing') add(r.number, 'missing')
  } else {
    for (const e of status.extras) add(e.number, 'extra')
    for (const a of status.announced) add(a.number, 'announced')
    for (const n of status.missing) add(n, 'missing')
  }
  // Every whole number below the highest present volume that nothing else explains is a gap too.
  const highest = Math.min(2000, Math.floor(Math.max(0, ...status.owned)))
  for (let n = 1; n <= highest; n++) add(n, 'missing')
  const top = Math.max(0, ...status.owned, ...status.requested.map((r) => r.number))
  add(Math.floor(top) + 1, 'next')

  return { offers: [...offers.values()].sort((a, b) => a.number - b.number), occupied }
}
