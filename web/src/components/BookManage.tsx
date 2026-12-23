import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useLayoutEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'
import { api } from '../api/client'
import type { Book } from '../api/books'
import type { Library } from '../api/libraries'
import { errorText } from '../lib/errors'
import { formatRelease, volumesKey, type VolumesStatus } from '../api/requests'
import { bookDetailPath } from './bookMeta'
import { volumeOffers, type Offer, type OfferKind } from '../api/volumeOffers'
import { volumesEditKey, type VolumesEdit } from '../api/volumes'
import { ConfirmButton } from './ConfirmButton'
import { SeriesCombobox, type SeriesChoice } from './SeriesCombobox'
import { Sheet } from './Sheet'
import './bookManage.css'

type SeriesResult = { book_id: number; library_id: number; series_id: number | null; series_title: string | null; number: number | null }
type DeleteResult = { book_id: number; library_id: number; series_id: number | null; file: 'trashed' | 'deleted' | 'kept' }

const icon = { width: 16, height: 16, viewBox: '0 0 24 24', fill: 'none', stroke: 'currentColor', strokeWidth: 2, strokeLinecap: 'round', strokeLinejoin: 'round', 'aria-hidden': true } as const
const SeriesIcon = () => (
  <svg {...icon}>
    <path d="M5 4h10a2 2 0 0 1 2 2v14H7a2 2 0 0 1-2-2zM17 8h2v12" />
    <path d="M9 9h4M9 13h4" />
  </svg>
)
const TrashIcon = () => (
  <svg {...icon}>
    <path d="M4 7h16M10 11v6M14 11v6M6 7l1 13h10l1-13M9 7V4h6v3" />
  </svg>
)

/** Library of a book, from the list the app already holds. */
function useBookLibrary(book: Book) {
  const libs = useQuery({ queryKey: ['libraries'], queryFn: () => api<Library[]>('GET', '/libraries') })
  return libs.data?.find((l) => l.id === book.library_id)
}

/** Everything that changes after a book moved or went away. */
function useRefresh() {
  const qc = useQueryClient()
  return () => {
    void qc.invalidateQueries({ queryKey: ['series'] })
    void qc.invalidateQueries({ queryKey: ['book'] })
    void qc.invalidateQueries({ queryKey: ['library'] })
    void qc.invalidateQueries({ queryKey: ['libraries'] })
  }
}

/**
 * The buttons to put a book into a series (or change or leave it) and to delete it, with their sheets.
 * Only given to librarians and admins; the server enforces the role as well.
 */
export function BookManage({ book, menu = false }: { book: Book; /** Menu items for ActionMenu instead of buttons. */ menu?: boolean }) {
  const { t } = useTranslation()
  const [open, setOpen] = useState<'series' | 'delete' | null>(null)
  const inSeries = book.series_id !== null
  const sheets = (
    <>
      {open === 'series' && <SeriesSheet book={book} onClose={() => setOpen(null)} />}
      {open === 'delete' && <DeleteSheet book={book} onClose={() => setOpen(null)} />}
    </>
  )
  if (menu) {
    return (
      <>
        <button type="button" role="menuitem" className="menuitem" onClick={() => setOpen('series')}>
          <SeriesIcon />
          {t(inSeries ? 'bookManage.changeSeries' : 'bookManage.addToSeries')}
        </button>
        <button type="button" role="menuitem" className="menuitem bad" onClick={() => setOpen('delete')}>
          <TrashIcon />
          {t('bookManage.delete')}
        </button>
        {sheets}
      </>
    )
  }
  return (
    <div className="book-manage">
      <button type="button" className="btn" onClick={() => setOpen('series')}>
        <SeriesIcon />
        {t(inSeries ? 'bookManage.changeSeries' : 'bookManage.addToSeries')}
      </button>
      <button type="button" className="btn danger" onClick={() => setOpen('delete')}>
        <TrashIcon />
        {t('bookManage.delete')}
      </button>
      {sheets}
    </div>
  )
}

function parseNumber(text: string): number | null | 'invalid' {
  const s = text.trim().replace(',', '.')
  if (s === '') return null
  if (!/^\d+(\.\d+)?$/.test(s)) return 'invalid'
  const n = Number(s)
  return n >= 0 && n <= 100000 ? n : 'invalid'
}

const KIND_ORDER: OfferKind[] = ['current', 'missing', 'extra', 'requested', 'announced', 'hidden', 'next']

/**
 * The list scrolls inside its own box. When it appears, the chosen volume is brought into view; only the box
 * scrolls, never the sheet or the page.
 */
function useShowSelected() {
  const box = useRef<HTMLDivElement>(null)
  useLayoutEffect(() => {
    const el = box.current?.querySelector<HTMLElement>('[aria-pressed="true"]')
    if (!box.current || !el) return
    const { scrollTop, clientHeight } = box.current
    if (el.offsetTop < scrollTop || el.offsetTop + el.offsetHeight > scrollTop + clientHeight) {
      box.current.scrollTop = el.offsetTop - (clientHeight - el.offsetHeight) / 2
    }
  }, [])
  return box
}

/** One line of number chips; a small muted word before each kind says what it is, so no headings are needed. */
function VolumePicker({ offers, value, onPick }: { offers: Offer[]; value: number | null; onPick: (n: number) => void }) {
  // With titles the volumes are told apart by name: one row each, the number in a column, the state at the end.
  return offers.some((o) => o.title) ? <VolumeRows offers={offers} value={value} onPick={onPick} /> : <VolumeChips offers={offers} value={value} onPick={onPick} />
}

function VolumeChips({ offers, value, onPick }: { offers: Offer[]; value: number | null; onPick: (n: number) => void }) {
  const { t } = useTranslation()
  const box = useShowSelected()
  const groups = KIND_ORDER.map((kind) => ({ kind, items: offers.filter((o) => o.kind === kind) })).filter((g) => g.items.length > 0)
  return (
    <div className="bm-vols" ref={box} role="group" aria-label={t('bookManage.pickVolume')}>
      {groups.map((g) => (
        <div className="bm-vol-group" key={g.kind}>
          <span className="bm-vol-tag">{t(`bookManage.tag.${g.kind}`)}</span>
          {g.items.map((o) => (
            <button
              type="button"
              key={o.number}
              className={`chip bm-vol${o.kind === 'hidden' ? ' dim' : ''}`}
              aria-pressed={value === o.number}
              aria-label={`${t('bookManage.volumeN', { n: o.number })}, ${t(`bookManage.tag.${o.kind}`)}`}
              onClick={() => onPick(o.number)}
            >
              {value === o.number && (
                <svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="3" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                  <path d="M5 12.5l4.5 4.5L19 7.5" />
                </svg>
              )}
              {o.number}
            </button>
          ))}
        </div>
      ))}
    </div>
  )
}

const Check = () => (
  <svg className="bm-row-check" width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
    <path d="M5 12.5l4.5 4.5L19 7.5" />
  </svg>
)

/** The offered volumes as a list: "3  Title  fehlt". Same selected look as the series list. */
function VolumeRows({ offers, value, onPick }: { offers: Offer[]; value: number | null; onPick: (n: number) => void }) {
  const { t, i18n } = useTranslation()
  const box = useShowSelected()
  return (
    <div className="bm-rows" ref={box} role="group" aria-label={t('bookManage.pickVolume')}>
      {offers.map((o) => {
        const tag = t(`bookManage.tag.${o.kind}`)
        const date = o.kind === 'announced' && o.date ? formatRelease(o.date, i18n.language) : ''
        const state = date ? `${tag} · ${date}` : tag
        const label = `${t('bookManage.volumeN', { n: o.number })}${o.title ? `: ${o.title}` : ''}, ${state}`
        return (
          <button type="button" key={o.number} className={`bm-row${o.kind === 'hidden' ? ' dim' : ''}`} aria-pressed={value === o.number} aria-label={label} title={o.title ? `${o.number}: ${o.title}` : undefined} onClick={() => onPick(o.number)}>
            <span className="bm-row-no">{o.number}</span>
            <span className={`bm-row-title${o.title ? '' : ' none'}`}>{o.title ?? ''}</span>
            <span className="bm-row-state">{state}</span>
            <Check />
          </button>
        )
      })}
    </div>
  )
}

function SeriesSheet({ book, onClose }: { book: Book; onClose: () => void }) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const refresh = useRefresh()
  const lib = useBookLibrary(book)
  const inSeries = book.series_id !== null
  const [choice, setChoice] = useState<SeriesChoice | null>(
    inSeries ? { kind: 'existing', series: { id: book.series_id!, title: book.series_title ?? '', book_count: 0, author: null, next_number: 1 } } : null,
  )
  const [number, setNumber] = useState(book.number !== null && inSeries ? String(book.number) : '')
  const [touched, setTouched] = useState(false)
  const [numberError, setNumberError] = useState(false)

  const picked = choice?.kind === 'existing' ? choice.series : null
  const vols = useQuery({
    queryKey: volumesKey(picked?.id ?? 0),
    queryFn: () => api<VolumesStatus>('GET', `/series/${picked!.id}/volumes-status`),
    enabled: picked !== null,
  })
  // The volume list of staff adds extras and hidden volumes; if it fails the status alone has to do.
  const edit = useQuery({
    queryKey: volumesEditKey(picked?.id ?? 0),
    queryFn: () => api<VolumesEdit>('GET', `/series/${picked!.id}/volumes-edit`),
    enabled: picked !== null,
  })
  const own = picked !== null && picked.id === book.series_id ? book.number : null
  // Both have to be there, so no partial list shows first.
  const offered = picked !== null && vols.data && (edit.data || edit.isError) ? volumeOffers(vols.data, edit.data, own) : null
  const parsed = parseNumber(number)
  const value = typeof parsed === 'number' ? parsed : null

  const put = useMutation({
    mutationFn: (body: Record<string, unknown>) => api<SeriesResult>('PUT', `/books/${book.id}/series`, body),
    onSuccess: (res) => {
      refresh()
      onClose()
      // The volume opens in its series; a book without one on its own page.
      navigate(bookDetailPath({ id: book.id, series_id: res.series_id }), { replace: true })
    },
  })

  // Picking a series suggests its next free number until the user has typed or chosen one.
  const pick = (c: SeriesChoice) => {
    setChoice(c)
    if (touched) return
    if (c.kind === 'new') setNumber('1')
    else if (c.series.id === book.series_id) setNumber(book.number !== null ? String(book.number) : '')
    else setNumber(String(c.series.next_number))
  }

  const ready = choice !== null
  const submit = () => {
    if (!choice) return
    const n = parseNumber(number)
    if (n === 'invalid') {
      setNumberError(true)
      return
    }
    setNumberError(false)
    put.mutate(choice.kind === 'existing' ? { series_id: choice.series.id, number: n } : { new_title: choice.title, number: n })
  }

  const managed = lib?.mode === 'managed'
  return (
    <Sheet
      open
      title={t(inSeries ? 'bookManage.changeSeries' : 'bookManage.addToSeries')}
      subtitle={book.title}
      onClose={onClose}
      footer={
        <>
          <button type="button" className="btn" onClick={onClose}>
            {t('actions.cancel')}
          </button>
          <button type="button" className="btn primary" disabled={!ready || put.isPending} onClick={submit}>
            {put.isPending ? t('bookManage.saving') : t('actions.save')}
          </button>
        </>
      }
    >
      <form className="bm-form" noValidate onSubmit={(e) => { e.preventDefault(); if (ready && !put.isPending) submit() }}>
        <div className="bm-field">
          <label htmlFor="bm-series">{t('bookManage.series')}</label>
          <SeriesCombobox id="bm-series" libraryId={book.library_id} value={choice} currentId={book.series_id} onChange={pick} />
        </div>

        {choice && (
          <div className="bm-field">
            <label htmlFor="bm-number">{t('bookManage.number')}</label>
            <input
              id="bm-number"
              className="bm-number"
              inputMode="decimal"
              autoComplete="off"
              value={number}
              aria-invalid={numberError || undefined}
              onChange={(e) => { setNumber(e.target.value); setTouched(true); setNumberError(false) }}
            />
            {value !== null && offered?.occupied.has(value) && !numberError && (
              <p className="bm-warn" role="status">{t('bookManage.taken', { n: value })}</p>
            )}
            {numberError && <p className="error small" role="alert">{t('bookManage.numberInvalid')}</p>}
            {offered && offered.offers.length > 0 && <VolumePicker key={picked!.id} offers={offered.offers} value={value} onPick={(n) => { setNumber(String(n)); setTouched(true); setNumberError(false) }} />}
          </div>
        )}

        {lib && <p className="bm-hint">{t(managed ? 'bookManage.noteManaged' : 'bookManage.noteReadonly')}</p>}
        {put.isError && <p className="error" role="alert">{errorText(t, put.error)}</p>}

        {inSeries && (
          <div className="bm-remove">
            <ConfirmButton
              label={t('bookManage.remove')}
              question={t('bookManage.removeQuestion', { title: book.title, series: book.series_title ?? '' })}
              disabled={put.isPending}
              onConfirm={() => put.mutate({})}
            />
          </div>
        )}
      </form>
    </Sheet>
  )
}

function DeleteSheet({ book, onClose }: { book: Book; onClose: () => void }) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const qc = useQueryClient()
  const refresh = useRefresh()
  const lib = useBookLibrary(book)
  const del = useMutation({
    mutationFn: () => api<DeleteResult>('DELETE', `/books/${book.id}`),
    onSuccess: (res) => {
      qc.removeQueries({ queryKey: ['book', book.id] })
      refresh()
      onClose()
      navigate(res.series_id !== null ? `/series/${res.series_id}` : `/library/${res.library_id}`, { replace: true })
    },
  })
  const days = lib?.originals_keep_days
  let fileText: string
  if (lib?.mode === 'managed') {
    fileText = days === 0 ? t('bookManage.fileNow') : days !== undefined && days > 0 ? t('bookManage.fileTrashDays', { count: days }) : days === undefined ? t('bookManage.fileTrash') : t('bookManage.fileTrashForever')
  } else {
    fileText = t('bookManage.fileKept')
  }
  return (
    <Sheet
      open
      title={t('bookManage.deleteTitle')}
      subtitle={book.title}
      onClose={onClose}
      footer={
        <>
          <button type="button" className="btn" onClick={onClose}>
            {t('actions.cancel')}
          </button>
          <button type="button" className="btn primary danger" disabled={del.isPending || !lib} onClick={() => del.mutate()}>
            {del.isPending ? t('bookManage.deleting') : t('bookManage.deleteConfirm')}
          </button>
        </>
      }
    >
      <div className="bm-delete-text" role="alertdialog" aria-label={t('bookManage.deleteQuestion', { title: book.title })}>
        <p className="bm-delete-title">{t('bookManage.deleteQuestion', { title: book.title })}</p>
        <p className="bm-note">{fileText}</p>
        <p className="bm-hint">{t('bookManage.deleteAlso')}</p>
        {del.isError && <p className="error" role="alert">{errorText(t, del.error)}</p>}
      </div>
    </Sheet>
  )
}
