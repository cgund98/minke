// Lists that the API keeps up to date with events. The protocol is in docs/reference/api/events.md.

interface Row {
  key: string
  revision?: number
}

export interface LiveList<R extends Row> {
  listId: string
  revision: number
  rows: R[]
}

export interface ListChange<R extends Row> {
  listId: string
  previousRevision: number
  revision: number
  rows?: R[] | null
  removed?: string[] | null
}

/** The list after a change, or nothing when something in between was missed. */
export function applyChange<R extends Row, L extends LiveList<R>>(
  list: L,
  change: ListChange<R>
): L | undefined {
  if (change.listId !== list.listId) return undefined
  if (change.revision <= list.revision) return list
  if (change.previousRevision > list.revision) return undefined
  const gone = new Set(change.removed)
  return {
    ...list,
    revision: change.revision,
    rows: mergeRows(
      list.rows.filter(({ key }) => !gone.has(key)),
      change.rows ?? []
    )
  }
}

/** Both lists as one. Of a row that is in both, the one that changed last stays. */
export function mergeRows<R extends Row>(rows: R[], more: R[]): R[] {
  const merged = new Map(rows.map((row) => [row.key, row]))
  for (const row of more) {
    const known = merged.get(row.key)
    if (!known || (row.revision ?? 0) >= (known.revision ?? 0)) merged.set(row.key, row)
  }
  return [...merged.values()]
}
