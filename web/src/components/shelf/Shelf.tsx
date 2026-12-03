import type { CSSProperties, ReactNode } from 'react'
import { ShelfBoard } from './ShelfBoard'

export type ShelfTag = { text: string; fresh?: boolean; /** Finished: marked with a tinted fill and a check mark. */ read?: boolean; progress?: number }

export type ShelfEntry = {
  key: string | number
  /** CSS width of the item, so the tags below line up with it. */
  width: string
  node: ReactNode
  tag?: ShelfTag
  /** Something under the board instead of or next to the tag, such as a button. */
  below?: ReactNode
}

/** One row of items standing on a board, with a small tag under each item. Scrolls sideways on overflow. */
export function Shelf({ entries, height, label }: { entries: ShelfEntry[]; height?: number; label?: string }) {
  const hasTags = entries.some((e) => e.tag || e.below)
  return (
    <div className="shelf" style={height ? ({ '--shelf-h': `${height}px` } as CSSProperties) : undefined}>
      {/* A scroll container must be keyboard reachable. */}
      <div className="shelf-scroll" role="group" aria-label={label} tabIndex={0}>
        <div className="shelf-inner">
          <div className="shelf-items">
            {entries.map((e) => (
              <div key={e.key} className="shelf-item" style={{ width: e.width }}>
                {e.node}
              </div>
            ))}
          </div>
          <ShelfBoard />
          {hasTags && (
            <div className="shelf-tags">
              {entries.map((e) => (
                <div key={e.key} className="shelf-tag-cell" style={{ width: e.width }}>
                  {e.tag && (
                    <span className={`tag${e.tag.fresh ? ' tag-new' : ''}${e.tag.read ? ' tag-read' : ''}`}>{e.tag.text}</span>
                  )}
                  {e.tag?.progress !== undefined && e.tag.progress > 0 && (
                    <span className="mini-bar" aria-hidden="true">
                      <span style={{ width: `${Math.round(e.tag.progress * 100)}%` }} />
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
