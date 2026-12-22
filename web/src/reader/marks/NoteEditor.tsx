// The note dialog: writes a new note (to a page or a passage), shows an existing one, edits and deletes it. A card next
// to the passage on wide screens; on phones a sheet at the bottom that stays above the on-screen keyboard.
import { motion, useDragControls, useIsPresent, useReducedMotion } from 'motion/react'
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent as ReactKeyboardEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { segStyle } from '../../components/seg'
import { useBackClose } from '../../components/useBackClose'
import { IconBack, IconClose, IconTrash } from '../icons'
import { markDate } from './match'
import type { Extent } from './passage'
import { place, type Place } from './place'
import type { Mark, MarksApi } from './useMarks'
import type { NoteTarget } from './useNotes'

const MAX_TEXT = 5000
const EXTENTS: Extent[] = ['word', 'sentence', 'paragraph']
const WIDTH = 400

/** Phone: how much of the window the on-screen keyboard covers at the bottom, and the height that is left. */
function useKeyboard(on: boolean) {
  const [state, setState] = useState({ inset: 0, height: typeof window === 'undefined' ? 0 : window.innerHeight })
  useLayoutEffect(() => {
    const vv = window.visualViewport
    if (!on || !vv) return
    const read = () => {
      // Pinched in, the visual viewport is small for another reason.
      const zoomed = vv.scale > 1.01
      const inset = zoomed ? 0 : Math.max(0, Math.round(window.innerHeight - vv.height - vv.offsetTop))
      const height = zoomed ? window.innerHeight : Math.round(vv.height)
      setState((s) => (s.inset === inset && s.height === height ? s : { inset, height }))
    }
    read()
    vv.addEventListener('resize', read)
    vv.addEventListener('scroll', read)
    return () => {
      vv.removeEventListener('resize', read)
      vv.removeEventListener('scroll', read)
    }
  }, [on])
  return state
}

export function NoteEditor({ target, marks, pageText, onClose, onDelete }: { target: NoteTarget; marks: MarksApi; pageText: (m: Pick<Mark, 'locator' | 'percent'>) => string; onClose: () => void; onDelete: (note: Mark) => void }) {
  const { t, i18n } = useTranslation()
  const reduce = useReducedMotion() ?? false
  const [phone] = useState(() => window.innerWidth <= 600)
  const kb = useKeyboard(phone)
  const box = useRef<HTMLDivElement>(null)
  const area = useRef<HTMLTextAreaElement>(null)
  const drag = useDragControls()
  // The tap that opened the dialog still sends its click, to the scrim: only a press that began there closes.
  const pressed = useRef(false)
  // While it leaves, the page underneath can be used again.
  const present = useIsPresent()

  const fresh = target.type === 'new'
  const [at, setAt] = useState(0)
  const list = useMemo(() => (target.type === 'open' ? target.ids.map((id) => marks.notes.find((n) => n.id === id)).filter((n) => n !== undefined) : []), [target, marks.notes])
  const note = list[Math.min(at, list.length - 1)]
  const [editing, setEditing] = useState(fresh || (target.type === 'open' && !!target.edit))
  const [text, setText] = useState(() => (target.type === 'open' && target.edit ? (note?.text ?? '') : ''))
  const [asking, setAsking] = useState(false)

  // ---- the passage of a new note ----
  const source = target.type === 'new' ? target.source : undefined
  const [extent, setExtent] = useState<Extent>('sentence')
  const passage = useMemo(() => source?.passage(extent) ?? null, [source, extent])
  useEffect(() => {
    if (!source) return
    source.preview(extent)
    return () => source.preview(null)
  }, [source, extent])

  const quote = fresh ? (passage?.quote ?? '') : (note?.quote ?? '')
  const spot = target.type === 'new' ? target.spot : note
  const dirty = editing && text.trim() !== (note?.text ?? '').trim()
  const canSave = editing && dirty && text.trim() !== ''

  // The note is gone (deleted elsewhere, or the server refused it): nothing left to show.
  const gone = !fresh && !note
  useEffect(() => {
    if (gone) onClose()
  }, [gone, onClose])

  const save = () => {
    if (!canSave) return
    const clean = text.trim()
    if (target.type === 'new') {
      marks.add({ kind: 'note', ...target.spot, ...(passage ? { locator: passage.cfi, quote: passage.quote } : {}), text: clean })
      onClose()
    } else if (note) {
      marks.update(note.id, clean)
      if (target.edit) onClose()
      else setEditing(false)
    }
  }
  /** Closes, but text that is not saved yet is only given up after a question. */
  const leave = useCallback(() => {
    if (dirty) setAsking(true)
    else onClose()
  }, [dirty, onClose])
  // The question takes a "back" of its own, so that the gesture never leaves the reader with text in the editor.
  useBackClose(!asking, leave)
  useBackClose(asking, () => setAsking(false))
  const cancel = () => {
    if (fresh || (target.type === 'open' && target.edit)) onClose()
    else setEditing(false)
  }

  // ---- keys and focus ----
  useEffect(() => {
    const on = (e: KeyboardEvent) => {
      if (e.key !== 'Escape' || e.isComposing) return
      e.preventDefault()
      if (asking) setAsking(false)
      else leave()
    }
    window.addEventListener('keydown', on)
    return () => window.removeEventListener('keydown', on)
  }, [asking, leave])
  const onKeyDown = (e: ReactKeyboardEvent) => {
    if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) {
      e.preventDefault()
      save()
    } else if (e.key === 'Tab') {
      // The focus stays in the dialog.
      const all = box.current?.querySelectorAll<HTMLElement>('button:not(:disabled), textarea')
      if (!all?.length) return
      const [first, last] = [all[0], all[all.length - 1]]
      const here = document.activeElement
      if (e.shiftKey ? here === first || here === box.current : here === last) {
        e.preventDefault()
        ;(e.shiftKey ? last : first).focus()
      }
    }
  }
  // Closing gives the focus back to where it was.
  const [opener] = useState(() => document.activeElement as HTMLElement | null)
  useEffect(
    () => () => {
      if (opener?.isConnected && !opener.closest('[inert]')) opener.focus({ preventScroll: true })
    },
    [opener],
  )

  // The field grows with its text.
  useLayoutEffect(() => {
    const el = area.current
    if (!el) return
    el.style.height = 'auto'
    el.style.height = `${el.scrollHeight + el.offsetHeight - el.clientHeight}px`
  }, [text, editing, kb.height])

  // ---- position (wide screens) ----
  const anchor = target.anchor
  const [pos, setPos] = useState<Place | null>(null)
  useLayoutEffect(() => {
    const el = box.current
    if (!el || phone || !anchor) return
    const measure = () => setPos(place(anchor, el.offsetWidth, el.offsetHeight))
    measure()
    const ro = new ResizeObserver(measure)
    ro.observe(el)
    window.addEventListener('resize', measure)
    return () => {
      ro.disconnect()
      window.removeEventListener('resize', measure)
    }
  }, [anchor, phone])

  // The card is hidden, and cannot take the focus, until it has been measured.
  const placed = phone || !anchor || pos !== null
  useLayoutEffect(() => {
    if (!placed) return
    const el = area.current
    if (editing && el) {
      el.focus({ preventScroll: true })
      el.setSelectionRange(el.value.length, el.value.length)
    } else if (!editing) box.current?.focus({ preventScroll: true })
  }, [editing, placed])

  if (gone) return null
  const date = note && markDate(note.created_at)
  const meta = [spot?.label, spot && pageText(spot), date && new Intl.DateTimeFormat(i18n.language, { dateStyle: 'medium' }).format(date)].filter(Boolean).join(' · ')
  const title = t(fresh ? 'reader.marks.newNote' : 'reader.marks.note')

  const motionProps = phone
    ? {
        initial: reduce ? { opacity: 0 } : { y: '100%' },
        animate: reduce ? { opacity: 1 } : { y: 0 },
        exit: reduce ? { opacity: 0 } : { y: '110%', transition: { duration: 0.22, ease: [0.4, 0, 0.8, 0.6] as const } },
        transition: reduce ? { duration: 0.12 } : ({ type: 'spring', stiffness: 420, damping: 40, mass: 0.9 } as const),
        drag: (reduce ? false : 'y') as false | 'y',
        dragControls: drag,
        dragListener: false,
        dragConstraints: { top: 0, bottom: 0 },
        dragElastic: { top: 0, bottom: 0.5 },
        onDragEnd: (_: unknown, info: { offset: { y: number }; velocity: { y: number } }) => {
          if (info.offset.y > 70 || info.velocity.y > 500) leave()
        },
        style: { bottom: kb.inset, maxHeight: Math.max(220, kb.height - 40) },
      }
    : {
        initial: reduce ? { opacity: 0 } : { opacity: 0, y: pos?.above ? 6 : -6, scale: 0.97 },
        animate: reduce ? { opacity: 1 } : { opacity: 1, y: 0, scale: 1 },
        exit: reduce ? { opacity: 0 } : { opacity: 0, y: -3, scale: 0.98 },
        transition: reduce ? { duration: 0.12 } : ({ type: 'spring', stiffness: 520, damping: 36, mass: 0.7 } as const),
        style: anchor
          ? { left: pos?.left ?? 0, top: pos?.top ?? 0, width: Math.min(WIDTH, window.innerWidth - 16), transformOrigin: pos?.origin, visibility: (pos ? 'visible' : 'hidden') as 'visible' | 'hidden' }
          : { width: Math.min(WIDTH, window.innerWidth - 16), transformOrigin: '100% 0%' },
      }

  return (
    <div className="mk-layer" data-leaving={!present}>
      {/* With changed text a tap beside the dialog does nothing: it must not cost what was written. */}
      <div className="mk-scrim" aria-hidden="true" onPointerDown={() => (pressed.current = true)} onMouseDown={(e) => e.preventDefault()} onClick={() => pressed.current && !dirty && onClose()} />
      <motion.div ref={box} className={phone ? 'mk-note mk-note-sheet' : anchor ? 'mk-note' : 'mk-note mk-note-top'} role="dialog" aria-modal="true" aria-label={title} tabIndex={-1} onKeyDown={onKeyDown} {...motionProps}>
        {phone && <button type="button" className="mk-grab" aria-label={t('actions.close')} onClick={leave} onPointerDown={(e) => drag.start(e)} />}
        <header className="mk-note-head">
          <div>
            <h2>{title}</h2>
            {meta && <p>{meta}</p>}
          </div>
          {!editing && list.length > 1 && (
            <div className="mk-step">
              <button type="button" className="btn icon rd-ib" aria-label={t('reader.marks.previousNote')} disabled={at === 0} onClick={() => setAt(at - 1)}>
                <IconBack width={18} height={18} />
              </button>
              <span>
                {at + 1} / {list.length}
              </span>
              <button type="button" className="btn icon rd-ib" aria-label={t('reader.marks.nextNote')} disabled={at >= list.length - 1} onClick={() => setAt(at + 1)}>
                <IconBack width={18} height={18} style={{ transform: 'rotate(180deg)' }} />
              </button>
            </div>
          )}
          <button type="button" className="btn icon rd-ib mk-note-x" aria-label={t('actions.close')} onClick={leave}>
            <IconClose />
          </button>
        </header>
        <div className="mk-note-body">
          {source && passage && (
            <div className="seg fill mk-extent" role="group" aria-label={t('reader.marks.extent')} style={segStyle(EXTENTS.length, EXTENTS.indexOf(extent))}>
              {EXTENTS.map((x) => (
                <button key={x} type="button" aria-pressed={x === extent} onClick={() => setExtent(x)}>
                  {t(`reader.marks.extents.${x}`)}
                </button>
              ))}
            </div>
          )}
          {quote && <blockquote className="mk-quote">{quote}</blockquote>}
          {editing ? (
            <textarea ref={area} rows={3} value={text} maxLength={MAX_TEXT} placeholder={t('reader.marks.placeholder')} aria-label={t('reader.marks.text')} onChange={(e) => setText(e.target.value)} />
          ) : (
            <p className="mk-note-text">{note?.text}</p>
          )}
          {editing && text.length > MAX_TEXT - 300 && <p className="mk-count">{t('reader.marks.charsLeft', { count: MAX_TEXT - text.length })}</p>}
        </div>
        <footer className="mk-note-foot">
          {asking ? (
            <>
              <span className="mk-ask" role="alert">
                {t('reader.marks.discardAsk')}
              </span>
              <button type="button" className="btn" onClick={onClose}>
                {t('reader.marks.discard')}
              </button>
              <button
                type="button"
                className="btn primary"
                onClick={() => {
                  setAsking(false)
                  area.current?.focus()
                }}
              >
                {t('reader.marks.keepWriting')}
              </button>
            </>
          ) : (
            <>
              {note && (
                <button type="button" className="btn icon rd-ib mk-delete" aria-label={t('reader.marks.deleteNote')} title={t('reader.marks.deleteNote')} onClick={() => onDelete(note)}>
                  <IconTrash />
                </button>
              )}
              {editing ? (
                <>
                  <button type="button" className="btn" onClick={cancel}>
                    {t('actions.cancel')}
                  </button>
                  <button type="button" className="btn primary" disabled={!canSave} onClick={save}>
                    {t('actions.save')}
                  </button>
                </>
              ) : (
                <button
                  type="button"
                  className="btn"
                  onClick={() => {
                    setText(note?.text ?? '')
                    setEditing(true)
                  }}
                >
                  {t('actions.edit')}
                </button>
              )}
            </>
          )}
        </footer>
      </motion.div>
    </div>
  )
}
