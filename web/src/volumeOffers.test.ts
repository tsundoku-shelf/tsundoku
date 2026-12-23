import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { VolumesStatus } from './requests.ts'
import type { VolumeEditRow, VolumesEdit } from './volumes.ts'
import { volumeOffers, type Offer } from './volumeOffers.ts'

const status = (over: Partial<VolumesStatus> = {}): VolumesStatus => ({
  series_id: 1,
  total: 6,
  checked_at: null,
  owned: [1, 2, 4],
  missing: [3, 6],
  titles: {},
  requested: [],
  announced: [],
  extras: [],
  marked_complete: false,
  watched: false,
  can_watch: false,
  finished: false,
  complete: false,
  request_status: 'pending',
  ...over,
})

const row = (number: number, st: VolumeEditRow['status'], over: Partial<VolumeEditRow> = {}): VolumeEditRow => ({
  number,
  status: st,
  owned: null,
  provider: { title: '', author: '', release_date: '', sources: [] },
  manual: { title: '', author: '', release_date: '' },
  hidden: false,
  added: false,
  ...over,
})

const edit = (rows: VolumeEditRow[], unlisted: VolumesEdit['unlisted'] = []): VolumesEdit => ({
  series_id: 1,
  total: 6,
  total_manual: false,
  total_locked: false,
  series_author: '',
  rows,
  unlisted,
})

const kinds = (offers: Offer[]) => offers.map((o) => `${o.number}:${o.kind}`)

const rows = [
  row(1, 'owned'),
  row(2, 'owned'),
  row(3, 'missing'),
  row(4, 'owned'),
  row(5, '', { hidden: true }),
  row(6, 'missing'),
  row(7, 'announced', { provider: { title: 'Seven', author: '', release_date: '2999-01', sources: [] } }),
  row(10.5, 'extra', { manual: { title: 'Special', author: '', release_date: '' } }),
]

test('offers extras and unlisted volumes, and hidden ones as hidden', () => {
  const { offers } = volumeOffers(status(), edit(rows, [{ number: 0, title: 'Zero', release_date: '' }, { number: 2.5, title: '', release_date: '' }]), null)
  assert.deepEqual(kinds(offers), ['0:extra', '2.5:extra', '3:missing', '5:hidden', '6:missing', '7:announced', '10.5:extra'])
  assert.equal(offers[0].title, 'Zero')
  assert.equal(offers.find((o) => o.number === 7)?.title, 'Seven')
  assert.equal(offers.find((o) => o.number === 7)?.date, '2999-01')
  assert.equal(offers.find((o) => o.number === 10.5)?.title, 'Special')
})

test('never offers occupied numbers, offers the own one as current', () => {
  const { offers, occupied } = volumeOffers(status(), edit(rows, [{ number: 4, title: '', release_date: '' }]), 2)
  assert.deepEqual([...occupied], [1, 4])
  assert.equal(offers.some((o) => o.number === 1 || o.number === 4), false)
  assert.equal(offers.find((o) => o.number === 2)?.kind, 'current')
})

test('a series marked complete is offered from the edit rows', () => {
  const vs = status({ missing: [], marked_complete: true, total: 6 })
  const { offers } = volumeOffers(vs, edit(rows), null)
  assert.deepEqual(kinds(offers), ['3:missing', '5:hidden', '6:missing', '7:announced', '10.5:extra'])
})

test('each number once, ascending, requested before the rest and the next number only if new', () => {
  const vs = status({ requested: [{ number: 6, request_id: 1, status: 'pending', progress: null, mine: true }] })
  const { offers } = volumeOffers(vs, edit(rows, [{ number: 10.5, title: '', release_date: '' }]), null)
  assert.deepEqual(kinds(offers), ['3:missing', '5:hidden', '6:requested', '7:announced', '10.5:extra'])
  const open = volumeOffers(status({ owned: [1, 2], missing: [] }), edit([]), null)
  assert.deepEqual(kinds(open.offers), ['3:next'])
})

test('works with the status alone', () => {
  const vs = status({ announced: [{ number: 7, date: '2999-01-01' }], extras: [{ number: 0.5, date: '' }] })
  const { offers } = volumeOffers(vs, undefined, null)
  assert.deepEqual(kinds(offers), ['0.5:extra', '3:missing', '5:next', '6:missing', '7:announced'])
  assert.equal(offers.find((o) => o.number === 7)?.date, '2999-01-01')
})
