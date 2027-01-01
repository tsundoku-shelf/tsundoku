import { useMemo, useRef, type CSSProperties, type ReactNode } from 'react'
import type { ReadToggleProps } from '../quickRead'
import { ReadRing } from '../ReadRing'
import { splitRows, useWidth } from './rows'
import { ShelfBoard } from './ShelfBoard'
import { COMPACT_QUERY, shelfMetrics, useMedia } from './spines'

export type ShelfTag = { /** First line of a caption: the title of the item, one line, centred. */ title?: string; /** Narrow cell: the title may wrap to two lines instead of being cut to a few letters. */ wrap?: boolean; text: string; fresh?: boolean; /** Finished: marked with a tinted fill and a check mark. */ read?: boolean; progress?: number; /** Title of the volume under the number and progress bar: up to two lines, centred. */ volTitle?: string; /** Tooltip of volTitle: the full title. */ volTitleFull?: string; /** Makes the tag the button that marks the item read or unread. */ toggle?: ReadToggleProps }

export type ShelfEntry = {
  key: string | number
  /** CSS width of the item, so the tags below line up with it. */
  width: string
  node: ReactNode
  /** The volume shown in the detail: lifted, with its tag marked. */
  selected?: boolean
  tag?: ShelfTag
  /** Something under the board instead of or next to the tag, such as a button. */
  below?: ReactNode
}

/** One row of items standing on a board, with a small tag under each item. A fanned bundle pushes its neighbours aside (SeriesBundle); the row clips sideways only. */
export function Shelf({ entries, height, label, gap }: { entries: ShelfEntry[]; height?: number; label?: string; /** Gap between the items in px, to line up several boards (opt-in). */ gap?: number }) {
  const hasTags = entries.some((e) => e.tag || e.below)
  return (
    <div className="shelf" style={height || gap !== undefined ? ({ ...(height ? { '--shelf-h': `${height}px` } : {}), ...(gap !== undefined ? { '--gap': `${gap}px` } : {}) } as CSSProperties) : undefined}>
      <div className="shelf-scroll" role="group" aria-label={label}>
        <div className="shelf-inner">
          <div className="shelf-items">
            {entries.map((e) => (
              <div key={e.key} className={`shelf-item${e.selected ? ' is-selected' : ''}`} style={{ width: e.width }}>
                {e.node}
              </div>
            ))}
          </div>
          <ShelfBoard />
          {hasTags && (
            <div className="shelf-tags">
              {entries.map((e) => (
                <div key={e.key} className={`shelf-tag-cell${e.selected ? ' is-selected' : ''}`} style={{ width: e.width }}>
                  {e.tag?.title && (
                    <span className={`cap-title${e.tag.wrap ? ' cap-title-wrap' : ''}`} title={e.tag.title}>
                      {e.tag.title}
                    </span>
                  )}
                  {e.tag && e.tag.text && <Tag tag={e.tag} />}
                  {e.tag?.progress !== undefined && e.tag.progress > 0 && (
                    <span className="mini-bar" aria-hidden="true">
                      <span style={{ width: `${Math.round(e.tag.progress * 100)}%` }} />
                    </span>
                  )}
                  {e.tag?.volTitle && (
                    <span className="vol-title" title={e.tag.volTitleFull ?? e.tag.volTitle}>
                      {e.tag.volTitle}
                    </span>
                  )}
                  {e.below}
                </div>
              ))}
            </div>
          )}
        </div>
      </div>
    </div>
  )
}

export function Tag({ tag }: { tag: ShelfTag }) {
  const { toggle } = tag
  const className = `tag${tag.fresh ? ' tag-new' : ''}${(toggle ? toggle.read : tag.read) ? ' tag-read' : ''}`
  if (!toggle) return <span className={className}>{tag.text}</span>
  return (
    <button type="button" className={`${className} tag-toggle`} aria-pressed={toggle.read} aria-label={toggle.label} title={toggle.hint ?? toggle.label} onClick={toggle.onToggle}>
      <ReadRing read={toggle.read} />
      <span className="tag-text">{tag.text}</span>
    </button>
  )
}

/** Items wrapped onto as many shelves as fit the width; each shelf has its own board and tags. */
export function Shelves<T>({ items, size, keyOf, entry, label, fit }: { fit?: (item: T, width: number, compact: boolean) => T; items: T[]; size: (item: T, compact: boolean) => number; keyOf: (item: T) => string | number; entry: (item: T) => ShelfEntry; label?: string }) {
  const box = useRef<HTMLDivElement>(null)
  const width = useWidth(box)
  const compact = useMedia(COMPACT_QUERY)
  const rows = useMemo(() => {
    const m = shelfMetrics(compact)
    return splitRows(fit ? items.map((it) => fit(it, width, compact)) : items, width, (it) => size(it, compact), m.gap, m.pad)
  }, [items, width, compact, size, fit])
  return (
    <div ref={box} className="shelves">
      {rows.map((row) => (
        <div key={keyOf(row[0])} className="shelf-row">
          <Shelf label={label} entries={row.map(entry)} />
        </div>
      ))}
    </div>
  )
}
