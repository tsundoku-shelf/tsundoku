import { useEffect, useLayoutEffect, useRef, useState, type ReactNode, type RefObject } from 'react'
import { createPortal } from 'react-dom'
import { useMediaQuery } from '../../lib/useMediaQuery'
import { useFocusTrap } from '../../lib/useFocusTrap'
import { popupLeft, popupPlacement, usePopupPosition, type PopupPlacement } from '../../lib/usePopupPosition'
import { Sheet } from '../Sheet'
import { useBackClose } from '../useBackClose'
import './boards.css'

type Pos = PopupPlacement & { left: number }

const HEIGHT = 440

/** The side is chosen for the full height, so the popover does not jump while its content loads. */
function position(anchor: DOMRect, panel: HTMLElement): Pos {
  const vw = document.documentElement.clientWidth
  const width = panel.offsetWidth
  return { ...popupPlacement(anchor, HEIGHT, window.innerHeight, { minHeight: 180, maxHeight: HEIGHT }), left: popupLeft(anchor.right - width, width, vw) }
}

type Props = {
  open: boolean
  onClose: () => void
  anchor: RefObject<HTMLElement | null>
  /** Heading of the popover. */
  title: string
  /** Heading of the sheet on a phone, where it differs. */
  sheetTitle?: string
  className?: string
  children: ReactNode
}

/** A popover at its button on wide screens, a sheet from the bottom on a phone. An element with `data-autofocus` gets
 * the focus. */
export function Popup(props: Props) {
  const phone = useMediaQuery('(max-width: 720px)')
  return phone ? <PhonePopup {...props} /> : props.open ? <Popover {...props} /> : null
}

const autofocus = (root: ParentNode | null) => root?.querySelector<HTMLElement>('[data-autofocus]')

function PhonePopup({ open, onClose, title, sheetTitle, className = '', children }: Props) {
  const body = useRef<HTMLDivElement>(null)
  // After the sheet has taken the focus itself.
  useEffect(() => {
    if (!open) return
    const timer = setTimeout(() => autofocus(body.current)?.focus(), 0)
    return () => clearTimeout(timer)
  }, [open])
  return (
    <Sheet open={open} title={sheetTitle ?? title} onClose={onClose} className={`board-sheet ${className}`}>
      <div ref={body} className="board-pop-body">
        {children}
      </div>
    </Sheet>
  )
}

function Popover({ onClose, anchor, title, className = '', children }: Props) {
  const panel = useRef<HTMLDivElement>(null)
  const [pos, setPos] = useState<Pos | null>(null)
  const trapTab = useFocusTrap(panel)
  useBackClose(true, onClose)
  const place = usePopupPosition(true, anchor, panel, position, setPos, onClose)
  useLayoutEffect(() => place(), [place])

  // Focus moves in once the panel is placed (a hidden element cannot take it) and back to the button afterwards.
  const placed = pos !== null
  useEffect(() => {
    if (!placed || panel.current?.contains(document.activeElement)) return
    ;(autofocus(panel.current) ?? panel.current)?.focus()
  }, [placed])
  useEffect(() => {
    const button = anchor.current
    return () => {
      if (document.activeElement === document.body) button?.focus()
    }
  }, [anchor])

  return createPortal(
    <div
      ref={panel}
      role="dialog"
      aria-label={title}
      tabIndex={-1}
      className={`board-pop ${className}`}
      style={pos ? { left: pos.left, top: pos.top, bottom: pos.bottom, maxHeight: pos.maxHeight } : { left: 0, top: 0, visibility: 'hidden' }}
      onKeyDown={(e) => {
        if (e.key === 'Escape') {
          // Not the page's Escape.
          e.preventDefault()
          e.stopPropagation()
          onClose()
          return
        }
        trapTab(e)
      }}
    >
      <h3 className="board-pop-title">{title}</h3>
      <div className="board-pop-body">{children}</div>
    </div>,
    document.body,
  )
}
