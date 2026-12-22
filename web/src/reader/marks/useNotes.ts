// State of the note editor and of the short messages about marks, shared by the three engines.
import { useCallback, useMemo, useState } from 'react'
import type { Extent } from './passage'
import type { Box } from './place'
import type { Mark, MarksApi } from './useMarks'

/** Where a new mark goes. */
export type Spot = Pick<Mark, 'locator' | 'percent' | 'label'>

/** A picked word whose surroundings can be noted (see WordHit in book/controller.ts). */
export type PassageSource = {
  passage: (extent: Extent) => { cfi: string; quote: string; rect: Box } | null
  preview: (extent: Extent | null) => void
}

export type NoteTarget =
  | { type: 'new'; spot: Spot; source?: PassageSource; anchor?: Box }
  | { type: 'open'; ids: string[]; edit?: boolean; anchor?: Box }

export type NotesUi = {
  target: NoteTarget | null
  open: (target: NoteTarget) => void
  close: () => void
  /** Notes that were just deleted, for the undo line. */
  deleted: Mark[] | null
  remove: (note: Mark) => void
  undo: () => void
  dismiss: () => void
  /** Sets a bookmark at the spot, or removes the ones that are there. */
  toggleBookmark: (here: Mark[], spot: Spot | null) => void
  /** What the last toggle did, for screen readers. */
  said: 'added' | 'removed' | null
}

export function useNotes(marks: MarksApi): NotesUi {
  const [target, setTarget] = useState<NoteTarget | null>(null)
  const [deleted, setDeleted] = useState<Mark[] | null>(null)
  const [said, setSaid] = useState<NotesUi['said']>(null)
  const { add, remove: removeMarks, restore } = marks
  const close = useCallback(() => setTarget(null), [])
  const dismiss = useCallback(() => setDeleted(null), [])
  const remove = useCallback(
    (note: Mark) => {
      removeMarks([note.id])
      setDeleted([note])
      setTarget(null)
    },
    [removeMarks],
  )
  const undo = useCallback(() => {
    if (deleted) restore(deleted)
    setDeleted(null)
  }, [deleted, restore])
  const toggleBookmark = useCallback(
    (here: Mark[], spot: Spot | null) => {
      if (here.length > 0) removeMarks(here.map((m) => m.id))
      else if (spot) add({ kind: 'bookmark', ...spot })
      else return
      setSaid(here.length > 0 ? 'removed' : 'added')
    },
    [add, removeMarks],
  )
  return useMemo(() => ({ target, open: setTarget, close, deleted, remove, undo, dismiss, toggleBookmark, said }), [target, close, deleted, remove, undo, dismiss, toggleBookmark, said])
}
