import { useQuery } from '@tanstack/react-query'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { BoardIcon, PlusIcon } from '../icons'
import type { BoardRef } from './logic'
import { NewBoardForm } from './NameForm'
import { Popup } from './Popup'
import { boardError, boardsQuery, useCreateBoard, useSetMember } from './queries'

/** "Add to a board" on a series or a book: the button and its popup with one checkbox per board. */
export function OnBoardButton({ item, title }: { item: BoardRef; title: string }) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const button = useRef<HTMLButtonElement>(null)
  return (
    <>
      <button ref={button} type="button" className="btn on-board" aria-haspopup="dialog" aria-expanded={open} aria-label={t('boards.addTo')} onClick={() => setOpen(!open)}>
        <BoardIcon />
        <span className="lbl-long">{t('boards.addTo')}</span>
        <span className="lbl-short">{t('boards.addToShort')}</span>
      </button>
      <Popup open={open} onClose={() => setOpen(false)} anchor={button} title={t('boards.addTitle', { title })} sheetTitle={t('boards.addTo')}>
        <Choices item={item} />
      </Popup>
    </>
  )
}

function Choices({ item }: { item: BoardRef }) {
  const { t } = useTranslation()
  const q = useQuery(boardsQuery(item))
  const member = useSetMember()
  const create = useCreateBoard()
  const [naming, setNaming] = useState(false)
  const more = useRef<HTMLButtonElement>(null)
  if (!q.data) {
    return q.isError ? (
      <div className="board-pop-note" role="alert">
        <span className="error">{t('errors.network')}</span>
        <button type="button" className="btn" onClick={() => void q.refetch()}>
          {t('loadError.retry')}
        </button>
      </div>
    ) : (
      <p className="board-pop-note muted" aria-busy>
        {t('library.loading')}
      </p>
    )
  }
  const none = q.data.length === 0
  return (
    <>
      {q.data.map((b) => (
        <label key={b.id} className="board-choice">
          <input type="checkbox" className="chk" checked={!!b.contains} onChange={(e) => member.mutate({ boardId: b.id, item, on: e.target.checked })} />
          <span className="board-choice-text">
            <span className="board-choice-name">{b.name}</span>
            <span className="board-choice-sub">{t('boards.entries', { count: b.item_count })}</span>
          </span>
        </label>
      ))}
      {member.isError && (
        <p className="error small" role="alert">
          {boardError(t, member.error, 'items')}
        </p>
      )}
      <div className={none ? undefined : 'board-pop-foot'}>
        {naming || none ? (
          <NewBoardForm
            busy={create.isPending}
            error={create.error}
            onSubmit={(name) =>
              create.mutate(
                { name, item },
                {
                  // The form goes away; the focus stays in the popup.
                  onSuccess: () => {
                    setNaming(false)
                    setTimeout(() => more.current?.focus(), 0)
                  },
                },
              )
            }
          />
        ) : (
          <button ref={more} type="button" className="board-more" onClick={() => setNaming(true)}>
            <PlusIcon />
            {t('boards.new')}
          </button>
        )}
      </div>
    </>
  )
}
