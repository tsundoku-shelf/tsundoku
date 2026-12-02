import type { CSSProperties } from 'react'
import { useTranslation } from 'react-i18next'
import type { Series } from '../../api'
import { SPINE_PALETTE, spineCount } from './spines'

const HEIGHTS = [146, 140, 150, 136, 144]

/** A series as a bundle of up to five spines with volume numbers. Colours come from the theme tokens. */
export function SeriesBundle({ series, onOpen }: { series: Series; onOpen: () => void }) {
  const { t } = useTranslation()
  const shown = spineCount(series)
  const more = series.book_count > shown
  const pair = (i: number) => `${(i % SPINE_PALETTE) + 1}`
  return (
    <button
      type="button"
      className="bundle"
      onClick={onOpen}
      aria-label={t('library.openSeries', { title: series.title, count: series.book_count })}
    >
      {Array.from({ length: shown }, (_, k) => {
        const last = k === shown - 1 && more
        const style = {
          '--h': `${HEIGHTS[k]}px`,
          '--a-bg': `var(--spine-${pair(series.id)}-bg)`,
          '--a-fg': `var(--spine-${pair(series.id)}-fg)`,
          '--b-bg': `var(--spine-${pair(series.id + 1)}-bg)`,
          '--b-fg': `var(--spine-${pair(series.id + 1)}-fg)`,
        } as CSSProperties
        return (
          <span key={k} className={`spine${!more && k === 4 ? ' spine-tilt' : ''}`} style={style} aria-hidden="true">
            <span className="spine-title">{series.title}</span>
            <span className="spine-no">{last ? `+${series.book_count - shown + 1}` : k + 1}</span>
          </span>
        )
      })}
    </button>
  )
}
