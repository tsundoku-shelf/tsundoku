// On touch devices a long press opens the browser's own menu (open in new tab, save image, share,
// copy link) or starts dragging a link or picture, which an app has no use for. This takes that away
// for touch and pen; the mouse and the keyboard menu key keep it, and so do text fields and plain
// text. iOS has no contextmenu event for its callout: that part is done in CSS.

const EDITABLE =
  'input:not([type=checkbox i], [type=radio i], [type=button i], [type=submit i], [type=reset i], [type=file i], [type=image i], [type=range i], [type=color i]), textarea, select, [contenteditable]:not([contenteditable=false i])'
/** The text layer of a PDF page while its selection mode is on. */
const PDF_SELECT = ".pdf-text[data-select='true']"
// .turn-root: the reader's page surface, where a touch can land on a plain div (the shield above a book's iframe).
// .bk-dict-scrim: comes to lie under the finger when a long press opens the dictionary card.
const PRESSABLE =
  'a, button, img, picture, svg, canvas, video, summary, [role="button"], [role="link"], [role="menuitem"], [role="option"], [role="tab"], .turn-root, .bk-dict-scrim'

/**
 * Whether the browser's long-press menu is to be suppressed. `target` may be a Text node or belong to
 * another document (iframe). `all`: everything that cannot be edited, plain text included.
 */
export function blocksMenu(pointerType: string, target: EventTarget | null, all = false): boolean {
  if (pointerType !== 'touch' && pointerType !== 'pen') return false
  const node = target as (Partial<Element> & { parentElement?: Element | null }) | null
  const el = node?.closest ? (node as Element) : node?.parentElement
  if (el?.closest(EDITABLE) || el?.closest(PDF_SELECT)) return false
  return all || !!el?.closest(PRESSABLE)
}

/** Installs the guard on a document. Events of an iframe do not reach its parent: each needs its own. */
export function installTouchMenuGuard(doc: Document, opts: { all?: boolean } = {}) {
  let last = ''
  doc.addEventListener('pointerdown', (e) => {
    last = (e as PointerEvent).pointerType
  }, true)
  // A menu opened by the keyboard after an earlier touch is not the touch's.
  doc.addEventListener('keydown', () => {
    last = ''
  }, true)
  doc.addEventListener('contextmenu', (e) => {
    // Safari and older engines send a plain MouseEvent without a pointer type.
    if (blocksMenu((e as PointerEvent).pointerType || last, e.target, opts.all)) e.preventDefault()
  }, true)
  doc.addEventListener('dragstart', (e) => {
    if (last === 'touch' || last === 'pen') e.preventDefault()
  }, true)
}
