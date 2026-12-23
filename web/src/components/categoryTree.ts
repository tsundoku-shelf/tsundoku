import type { CategoryNode } from '../api/requests'

export type Row = { node: CategoryNode; parent: CategoryNode | null }

export const flatten = (tree: CategoryNode[]): Row[] => tree.flatMap((g) => [{ node: g, parent: null }, ...g.children.map((c) => ({ node: c, parent: g }))])

export const ids = (g: CategoryNode) => [g.id, ...g.children.map((c) => c.id)]
const sorted = (v: Iterable<number>) => [...new Set(v)].sort((a, b) => a - b)

/** Is every member of the group (the group itself and all its children) selected? */
export function full(g: CategoryNode, on: Set<number>) {
  return on.has(g.id) && g.children.every((c) => on.has(c.id))
}

/** Toggles a row. A group row selects or clears the whole group; a child row keeps the group's own ID in step. */
export function toggleRow(row: Row, value: number[]): number[] {
  const on = new Set(value)
  const { node, parent } = row
  if (!parent) {
    const clear = full(node, on)
    for (const i of ids(node)) {
      if (clear) on.delete(i)
      else on.add(i)
    }
    return sorted(on)
  }
  if (on.has(node.id)) {
    on.delete(node.id)
    on.delete(parent.id)
  } else {
    on.add(node.id)
    if (parent.children.every((c) => on.has(c.id))) on.add(parent.id)
  }
  return sorted(on)
}

type Chip = { key: string; label: string; remove: number[] }

/** What the field shows: one chip for a whole group, one per child otherwise, the bare number for IDs Prowlarr does not list. */
export function chipsOf(tree: CategoryNode[], value: number[]): Chip[] {
  const on = new Set(value)
  const known = new Set<number>()
  const out: Chip[] = []
  for (const g of tree) {
    ids(g).forEach((i) => known.add(i))
    if (full(g, on)) {
      out.push({ key: String(g.id), label: g.name, remove: ids(g) })
      continue
    }
    if (on.has(g.id)) out.push({ key: String(g.id), label: g.name, remove: [g.id] })
    for (const c of g.children) if (on.has(c.id)) out.push({ key: String(c.id), label: c.name, remove: [c.id, g.id] })
  }
  for (const i of value) if (!known.has(i)) out.push({ key: String(i), label: String(i), remove: [i] })
  return out
}
