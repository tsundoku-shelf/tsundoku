import { Fragment } from 'react'
import { Link } from 'react-router'
import { displayName } from './authors'

/** An author's name as a link to their page. */
export function AuthorLink({ id, name, display }: { id: number; name: string; display?: string }) {
  return (
    <Link to={`/author/${id}`} className="author-link">
      {display || displayName(name)}
    </Link>
  )
}

/** Names as links, separated by commas. */
export function AuthorList({ people }: { people: { id: number; name: string; display_name?: string }[] }) {
  return (
    <>
      {people.map((a, i) => (
        <Fragment key={a.id}>
          {i > 0 && ', '}
          <AuthorLink id={a.id} name={a.name} display={a.display_name} />
        </Fragment>
      ))}
    </>
  )
}
