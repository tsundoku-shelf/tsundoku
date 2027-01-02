import { useQueries, useQuery } from '@tanstack/react-query'
import { useCallback, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { Library } from '../../api/libraries'
import { ActionMenu, MenuConfirm } from '../ActionMenu'
import { AllRead } from '../HideRead'
import { ChevronIcon, ListIcon, PencilIcon, PlusIcon, TrashIcon } from '../icons'
import { LoadError } from '../LoadError'
import { fitItem, itemKey, itemSize, type LibraryItem } from '../shelf/entries'
import { filterRead } from '../shelf/hideRead'
import type { ShelfEntry } from '../shelf/Shelf'
import { VirtualShelves, type ShelfSection } from '../shelf/VirtualShelves'
import type { LibraryOrder, LibrarySortField } from '../useLibrarySort'
import { AddToBoard } from './AddToBoard'
import { filterKind, moveEntry } from './logic'
import { NameDialog } from './NameForm'
import { OrderSheet } from './OrderSheet'
import { Popup } from './Popup'
import { boardError, boardItemsQuery, boardsQuery, useDeleteBoard, useOrderBoards, type Board } from './queries'
import './boards.css'

type Open = { kind: 'new' } | { kind: 'rename' | 'order'; id: number }

type Props = {
  libraries: Library[]
  filter: 'all' | Library['kind']
  sort: LibrarySortField
  order: LibraryOrder
  /** The saved sort has arrived. */
  ready: boolean
  hideRead: boolean
  onShowRead: () => void
  entry: (item: LibraryItem) => ShelfEntry
}

/** The view "Boards" of the library: one shelf section per board of the user. */
export function BoardsView({ libraries, filter, sort, order, ready, hideRead, onShowRead, entry }: Props) {
  const { t } = useTranslation()
  const boards = useQuery(boardsQuery())
  const lists = useQueries({
    queries: (boards.data ?? []).map((b) => ({ ...boardItemsQuery(b.id, sort, order), enabled: ready })),
    combine: (rs) => rs.map((r) => ({ items: r.data, error: r.isError, retry: () => void r.refetch() })),
  })
  const reorder = useOrderBoards()
  const { mutate: removeBoard, error: removeError } = useDeleteBoard()
  const { mutate: orderBoards } = reorder

  const [open, setOpen] = useState<Open | null>(null)
  // The button to give the focus back to: the menu item that opened a dialog is gone by then.
  const opener = useRef<HTMLElement | null>(null)
  const show = useCallback((next: Open, from: HTMLElement | null) => {
    opener.current = from
    setOpen(next)
  }, [])
  const close = () => {
    setOpen(null)
    setTimeout(() => {
      if (opener.current?.isConnected && document.activeElement === document.body) opener.current.focus()
    }, 0)
  }

  const sections = useMemo<ShelfSection<LibraryItem>[]>(
    () =>
      (boards.data ?? []).map((b, i) => {
        const { items, error, retry } = lists[i] ?? {}
        const ofKind = items && filterKind(items, filter, libraries)
        const { shown, hidden } = filterRead(ofKind, hideRead)
        const move = (by: -1 | 1) => orderBoards(moveEntry(boards.data!.map((x) => x.id), i, i + by))
        return {
          key: b.id,
          label: b.name,
          items: shown,
          head: (
            <BoardHead
              board={b}
              hidden={hidden}
              first={i === 0}
              last={i === boards.data!.length - 1}
              libraries={libraries}
              sort={sort}
              order={order}
              onOpen={show}
              onMove={move}
              onDelete={() => removeBoard(b.id)}
            />
          ),
          note: error && !items ? (
            <LoadError onRetry={retry} />
          ) : items?.length === 0 ? (
            <p className="muted board-note">{t('boards.emptyBoard')}</p>
          ) : ofKind?.length === 0 && filter !== 'all' ? (
            <p className="muted board-note">{t('boards.noneOfKind', { kind: t(`kinds.${filter}`) })}</p>
          ) : shown?.length === 0 ? (
            <AllRead onShow={onShowRead} />
          ) : undefined,
        }
      }),
    [boards.data, lists, filter, libraries, hideRead, sort, order, show, orderBoards, removeBoard, onShowRead, t],
  )

  const newButton = (
    <button type="button" className="btn boards-new" aria-haspopup="dialog" onClick={(e) => show({ kind: 'new' }, e.currentTarget)}>
      <PlusIcon />
      {t('boards.new')}
    </button>
  )
  const target = open && open.kind !== 'new' ? boards.data?.find((b) => b.id === open.id) : undefined
  const failed = reorder.error ?? removeError

  return (
    <>
      {failed != null && (
        <p className="error" role="alert">
          {boardError(t, failed, 'boards')}
        </p>
      )}
      {!boards.data ? (
        boards.isError ? <LoadError onRetry={() => void boards.refetch()} /> : <div className="shelf-skeleton" aria-busy />
      ) : boards.data.length === 0 ? (
        <div className="boards-empty">
          <h2>{t('boards.emptyTitle')}</h2>
          <p className="muted">{t('boards.emptyText')}</p>
          {newButton}
        </div>
      ) : (
        <>
          <VirtualShelves sections={sections} size={itemSize} fit={fitItem} keyOf={itemKey} entry={entry} restoreKey={`/library?view=boards&kind=${filter}`} />
          {newButton}
        </>
      )}
      {open?.kind === 'new' && <NameDialog onClose={close} />}
      {open?.kind === 'rename' && target && <NameDialog board={target} onClose={close} />}
      {open?.kind === 'order' && target && <OrderSheet board={target} onClose={close} />}
    </>
  )
}

function BoardHead({
  board,
  hidden,
  first,
  last,
  libraries,
  sort,
  order,
  onOpen,
  onMove,
  onDelete,
}: {
  board: Board
  /** Entries the "hide read" switch hides. */
  hidden: number
  first: boolean
  last: boolean
  libraries: Library[]
  sort: LibrarySortField
  order: LibraryOrder
  onOpen: (next: Open, from: HTMLElement | null) => void
  onMove: (by: -1 | 1) => void
  onDelete: () => void
}) {
  const { t } = useTranslation()
  const [adding, setAdding] = useState(false)
  const plus = useRef<HTMLButtonElement>(null)
  const menu = useRef<HTMLSpanElement>(null)
  const dialog = (kind: 'rename' | 'order') => onOpen({ kind, id: board.id }, menu.current?.querySelector('button') ?? null)
  const addTitle = t('boards.putOn', { name: board.name })
  const addLabel = t('boards.addEntries', { name: board.name })
  return (
    <div className="section-head board-head">
      <div className="board-name">
        <h2 className="label" title={board.name}>
          {board.name}
        </h2>
      </div>
      <span className="meta">
        {t('boards.entries', { count: board.item_count })}
        {hidden > 0 && ` · ${t('library.hidden', { count: hidden })}`}
      </span>
      <button ref={plus} type="button" className="btn icon board-btn" aria-haspopup="dialog" aria-expanded={adding} aria-label={addLabel} title={addLabel} onClick={() => setAdding(!adding)}>
        <PlusIcon size={20} />
      </button>
      <span ref={menu} className="board-menu">
        <ActionMenu label={t('boards.actions', { name: board.name })}>
          <button type="button" role="menuitem" className="menuitem" onClick={() => dialog('rename')}>
            <PencilIcon />
            {t('boards.rename')}
          </button>
          <button type="button" role="menuitem" className="menuitem" onClick={() => dialog('order')}>
            <ListIcon size={16} />
            {t('boards.order')}
          </button>
          {!first && (
            <button type="button" role="menuitem" className="menuitem" onClick={() => onMove(-1)}>
              <ChevronIcon up />
              {t('boards.moveUp')}
            </button>
          )}
          {!last && (
            <button type="button" role="menuitem" className="menuitem" onClick={() => onMove(1)}>
              <ChevronIcon />
              {t('boards.moveDown')}
            </button>
          )}
          <MenuConfirm icon={<TrashIcon />} label={t('boards.delete')} question={t('boards.deleteAsk', { name: board.name })} onConfirm={onDelete} />
        </ActionMenu>
      </span>
      <Popup open={adding} onClose={() => setAdding(false)} anchor={plus} title={addTitle} className="board-add">
        <AddToBoard board={board} sort={sort} order={order} libraries={libraries} />
      </Popup>
    </div>
  )
}
