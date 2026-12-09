import { Fragment } from 'react'
import { Link } from 'react-router'

/** An author's name as a link to their page. */
export function AuthorLink({ id, name }: { id: number; name: string }) {
  return (
    <Link to={`/author/${id}`} className="author-link">
      {name}
    </Link>
  )
}

/** Names as links, separated by commas. */
export function AuthorList({ people }: { people: { id: number; name: string }[] }) {
  return (
    <>
      {people.map((a, i) => (
        <Fragment key={a.id}>
          {i > 0 && ', '}
          <AuthorLink id={a.id} name={a.name} />
        </Fragment>
      ))}
    </>
  )
}
