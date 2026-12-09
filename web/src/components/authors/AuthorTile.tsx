import type { TFunction } from 'i18next'
import type { CSSProperties } from 'react'
import { Link } from 'react-router'
import { Cover } from '../shelf/Cover'
import type { ShelfEntry } from '../shelf/Shelf'
import { displayName, lifeYears, type AuthorSummary } from './authors'
import { Monogram } from './Monogram'

/** Least width of a tile in px; the board widens the tiles to fill its width (see VirtualShelves `tile`). */
export const tileMin = (compact: boolean) => (compact ? 104 : 176)

/** The portrait: a monogram plate with up to three covers of their works leaning behind it. A link for the pointer only;
 * the caption under the board is the one for the keyboard and screen readers. */
function Portrait({ author }: { author: AuthorSummary }) {
  return (
    <Link to={`/author/${author.id}`} className="au-tile" tabIndex={-1} aria-hidden="true">
      <span className="au-group">
        <span className="au-fan">
          {author.covers.map((c, k) => (
            <span key={k} className="au-cv" style={{ '--k': k } as CSSProperties}>
              <Cover src={c.cover_url} title={c.title} style={c.cover_color ? { background: c.cover_color } : undefined} />
            </span>
          ))}
        </span>
        <Monogram name={author.name} sortName={author.sort_name} portrait={author.portrait_url} className="au-plate" />
      </span>
    </Link>
  )
}

/** Name, life years and the counts, under the board. */
function Caption({ author, t }: { author: AuthorSummary; t: TFunction }) {
  const years = lifeYears(author.born, author.died)
  const counts = [author.series_count > 0 && t('library.series', { count: author.series_count }), author.book_count > 0 && t('library.volumes', { count: author.book_count })].filter(Boolean).join(' · ')
  return (
    <Link to={`/author/${author.id}`} className="au-cap" aria-label={t('authors.open', { name: displayName(author.name) })}>
      <span className="au-name" title={displayName(author.name)}>
        {displayName(author.name)}
      </span>
      {years && <span className="au-years">{years}</span>}
      {counts && <span className="au-counts">{counts}</span>}
    </Link>
  )
}

/** An author as an item of the shelves. */
export function authorEntry(author: AuthorSummary, t: TFunction): ShelfEntry {
  return { key: author.id, width: 'var(--tile-w)', node: <Portrait author={author} />, below: <Caption author={author} t={t} /> }
}
