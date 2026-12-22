// What bookmarks and notes put on top of the reader: the note editor, the undo line and the error message.
import { AnimatePresence, motion, useReducedMotion } from 'motion/react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { UNDO_MS } from './match'
import { NoteEditor } from './NoteEditor'
import type { Mark, MarksApi } from './useMarks'
import type { NotesUi } from './useNotes'
import './marks.css'

export function MarksLayer({ marks, notes, pageText }: { marks: MarksApi; notes: NotesUi; pageText: (m: Pick<Mark, 'locator' | 'percent'>) => string }) {
  const { t } = useTranslation()
  const reduce = useReducedMotion() ?? false
  const { target, deleted, undo, dismiss, said } = notes
  useEffect(() => {
    if (!deleted) return
    const timer = setTimeout(dismiss, UNDO_MS)
    return () => clearTimeout(timer)
  }, [deleted, dismiss])
  // An error shows for a while when it appears; the api keeps it until something works again.
  const [seen, setSeen] = useState<MarksApi['error']>(null)
  const error = marks.error !== seen ? marks.error : null
  if (!marks.error && seen) setSeen(null)
  useEffect(() => {
    if (!error) return
    const timer = setTimeout(() => setSeen(error), UNDO_MS)
    return () => clearTimeout(timer)
  }, [error])

  const snack = error ? 'error' : deleted ? 'deleted' : null
  return (
    <>
      <AnimatePresence>{target && <NoteEditor key="note" target={target} marks={marks} pageText={pageText} onClose={notes.close} onDelete={notes.remove} />}</AnimatePresence>
      <div className="mk-snacks">
        <span className="mk-sr" role="status">
          {said && t(said === 'added' ? 'reader.marks.bookmarkAdded' : 'reader.marks.bookmarkRemoved')}
        </span>
        <div role="status">
          <AnimatePresence>
            {snack && (
              <motion.div
                key={snack}
                className="mk-snack"
                initial={{ opacity: 0, y: reduce ? 0 : 12 }}
                animate={{ opacity: 1, y: 0 }}
                exit={{ opacity: 0, y: reduce ? 0 : 6 }}
                transition={{ duration: reduce ? 0.12 : 0.24, ease: [0.2, 0.8, 0.2, 1] }}
              >
                <span>{snack === 'error' ? t(error === 'load' ? 'reader.marks.loadError' : 'reader.marks.saveError') : t('reader.marks.noteDeleted')}</span>
                {snack === 'deleted' && (
                  <button type="button" className="mk-undo" onClick={undo}>
                    {t('reader.marks.undo')}
                  </button>
                )}
              </motion.div>
            )}
          </AnimatePresence>
        </div>
      </div>
    </>
  )
}
