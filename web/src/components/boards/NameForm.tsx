import { useEffect, useRef, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Dialog } from '../PasswordDialog'
import { StatusNote } from '../StatusNote'
import { boardError, NAME_MAX, useCreateBoard, useRenameBoard, type Board } from './queries'

function NameInput({ value, onChange, focus }: { value: string; onChange: (v: string) => void; focus?: boolean }) {
  const { t } = useTranslation()
  const input = useRef<HTMLInputElement>(null)
  useEffect(() => {
    if (focus) input.current?.focus()
  }, [focus])
  return (
    <input ref={input} data-autofocus className="board-input" type="text" required maxLength={NAME_MAX} autoComplete="off" aria-label={t('boards.name')} placeholder={t('boards.name')} value={value} onChange={(e) => onChange(e.target.value)} />
  )
}

/** The inline name field of "New board" in a popup; `extra` stands beside the button. */
export function NewBoardForm({ busy, error, onSubmit, extra }: { busy: boolean; error: unknown; onSubmit: (name: string) => void; extra?: ReactNode }) {
  const { t } = useTranslation()
  const [name, setName] = useState('')
  return (
    <form
      className="board-new"
      onSubmit={(e) => {
        e.preventDefault()
        if (name.trim() && !busy) onSubmit(name.trim())
      }}
    >
      <NameInput value={name} onChange={setName} focus />
      {error != null && (
        <p className="error small" role="alert">
          {boardError(t, error, 'boards')}
        </p>
      )}
      <div className="board-new-foot">
        {extra}
        <button type="submit" className="btn primary" disabled={busy || !name.trim()}>
          {t('boards.create')}
        </button>
      </div>
    </form>
  )
}

/** The dialog for a new board (without `board`) or for renaming one. */
export function NameDialog({ board, onClose }: { board?: Board; onClose: () => void }) {
  const { t } = useTranslation()
  const [name, setName] = useState(board?.name ?? '')
  const create = useCreateBoard()
  const rename = useRenameBoard()
  const m = board ? rename : create
  const done = { onSuccess: onClose }
  return (
    <Dialog title={t(board ? 'boards.renameTitle' : 'boards.new')} onClose={onClose}>
      <form
        className="ac-dform"
        onSubmit={(e) => {
          e.preventDefault()
          const next = name.trim()
          if (!next || m.isPending) return
          if (board) rename.mutate({ id: board.id, name: next }, done)
          else create.mutate({ name: next }, done)
        }}
      >
        <NameInput value={name} onChange={setName} />
        {m.error != null && <StatusNote kind="error">{boardError(t, m.error, 'boards')}</StatusNote>}
        <div className="ac-dialog-foot">
          <button type="button" className="ac-btn" onClick={onClose}>
            {t('actions.cancel')}
          </button>
          <button type="submit" className="ac-btn primary" disabled={m.isPending || !name.trim()}>
            {t(board ? 'actions.save' : 'boards.create')}
          </button>
        </div>
      </form>
    </Dialog>
  )
}
