// Small changes of a Follow record, used by the download store and by follow.ts.
import type { Follow } from './idb'

/** The volumes are dealt with: never downloaded by themselves (again), and their failures are forgotten. */
export function addKnown(f: Follow, ids: number[]): Follow {
  const added = ids.filter((id) => !f.known.includes(id))
  if (added.length === 0 && !ids.some((id) => f.problems[id])) return f
  return { ...f, known: [...f.known, ...added], problems: withoutProblems(f.problems, ids) }
}

export function withoutProblems(problems: Follow['problems'], ids: number[]): Follow['problems'] {
  const next = { ...problems }
  for (const id of ids) delete next[id]
  return next
}

export function addProblem(f: Follow, bookId: number, at: string, quota: boolean, free: number | null): Follow {
  const n = (f.problems[bookId]?.n ?? 0) + 1
  return { ...f, problems: { ...f.problems, [bookId]: { n, at, ...(quota && { quota, free }) } } }
}
