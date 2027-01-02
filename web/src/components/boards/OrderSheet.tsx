import { useQuery } from '@tanstack/react-query'
import { Reorder, useDragControls } from 'motion/react'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ChevronIcon, GripIcon, TrashIcon } from '../icons'
import type { LibraryItem } from '../shelf/entries'
import { Sheet } from '../Sheet'
import { moveEntry, refKey, refOf, volumeCaption } from './logic'
import { boardError, boardItemsQuery, useOrderItems, useSetMember, type Board } from './queries'
import './boards.css'

/** "Arrange entries": the entries of a board in the user's own order, moved by the handle or the arrows. */
export function OrderSheet({ board, onClose }: { board: Board; onClose: () => void }) {
  const { t } = useTranslation()
  const q = useQuery(boardItemsQuery(board.id, 'own', 'asc'))
  const save = useOrderItems(board.id)
  const member = useSetMember()
  const byKey = new Map(q.data?.map((it) => [refKey(refOf(it)), it]))
  const serverKeys = [...byKey.keys()]
  const base = serverKeys.join(',')
  // The order while dragging; a new list from the server replaces it.
  const [local, setLocal] = useState<{ base: string; keys: string[] } | null>(null)
  const keys = local?.base === base ? local.keys : serverKeys
  const list = useRef<HTMLOListElement>(null)

  const commit = (next: string[]) => {
    if (next.join(',') !== base) save.mutate(next.flatMap((k) => (byKey.has(k) ? [refOf(byKey.get(k)!)] : [])))
  }
  /** Keyboard focus stays with the entry (its DOM node moves) or goes to the next one. */
  const focus = (key: string | undefined, ...actions: string[]) =>
    requestAnimationFrame(() => {
      for (const a of actions) {
        const el = list.current?.querySelector<HTMLButtonElement>(`[data-key="${key}"] [data-act="${a}"]:not(:disabled)`)
        if (el) return el.focus()
      }
      // Nothing left to focus: stay in the sheet, so Escape still closes it.
      list.current?.closest<HTMLElement>('[role="dialog"]')?.focus()
    })
  const move = (key: string, by: -1 | 1) => {
    const from = keys.indexOf(key)
    const next = moveEntry(keys, from, from + by)
    if (next === keys) return
    commit(next)
    focus(key, by < 0 ? 'up' : 'down', by < 0 ? 'down' : 'up')
  }
  const remove = (key: string) => {
    const at = keys.indexOf(key)
    member.mutate({ boardId: board.id, item: refOf(byKey.get(key)!), on: false })
    focus(keys[at + 1] ?? keys[at - 1], 'remove')
  }

  return (
    <Sheet open title={t('boards.order')} subtitle={board.name} onClose={onClose} className="board-order">
      {(save.isError || member.isError) && (
        <p className="error small" role="alert">
          {boardError(t, save.error ?? member.error, 'items')}
        </p>
      )}
      {q.isError && !q.data && (
        <p className="error" role="alert">
          {t('errors.network')}
        </p>
      )}
      {q.isPending && <p className="muted">{t('library.loading')}</p>}
      {q.data?.length === 0 && <p className="muted">{t('boards.emptySheet')}</p>}
      <Reorder.Group ref={list} as="ol" axis="y" values={keys} onReorder={(next: string[]) => setLocal({ base, keys: next })} className="board-list">
        {keys.map((key, i) => (
          <Row key={key} id={key} item={byKey.get(key)!} first={i === 0} last={i === keys.length - 1} move={move} remove={remove} onDrop={() => commit(keys)} />
        ))}
      </Reorder.Group>
    </Sheet>
  )
}

function Row({ id, item, first, last, move, remove, onDrop }: { id: string; item: LibraryItem; first: boolean; last: boolean; move: (key: string, by: -1 | 1) => void; remove: (key: string) => void; onDrop: () => void }) {
  const { t } = useTranslation()
  const controls = useDragControls()
  const title = item.type === 'series' ? item.series.title : volumeCaption(item.book)
  const cover = item.type === 'series' ? item.series.cover_url : item.book.cover_url
  return (
    <Reorder.Item as="li" value={id} data-key={id} dragListener={false} dragControls={controls} onDragEnd={onDrop} className="board-entry">
      {/* The handle is for the pointer; the arrows do the same for the keyboard. */}
      <span className="board-grip" title={t('boards.drag', { title })} aria-hidden="true" onPointerDown={(e) => controls.start(e)}>
        <GripIcon />
      </span>
      <span className="board-thumb" aria-hidden="true">
        {cover && <img src={cover} alt="" draggable={false} loading="lazy" decoding="async" />}
      </span>
      <span className="board-entry-title">{title}</span>
      <button type="button" className="btn icon sm" data-act="up" disabled={first} aria-label={t('boards.entryUp', { title })} onClick={() => move(id, -1)}>
        <ChevronIcon up />
      </button>
      <button type="button" className="btn icon sm" data-act="down" disabled={last} aria-label={t('boards.entryDown', { title })} onClick={() => move(id, 1)}>
        <ChevronIcon />
      </button>
      <button type="button" className="btn icon sm danger" data-act="remove" aria-label={t('boards.entryRemove', { title })} title={t('actions.remove')} onClick={() => remove(id)}>
        <TrashIcon />
      </button>
    </Reorder.Item>
  )
}
