interface Project {
  id: string
  name: string
  folder: string
  createdAt: string
}

/**
 * What to call each project, by ID. The oldest one with a name keeps it, so that opening another
 * folder changes no name on the screen. The others add as much of the path as tells them apart.
 */
export function projectNames(projects: Project[]): Map<string, string> {
  const names = new Map<string, string>()
  const taken = new Set<string>()
  for (const { id, name, folder } of projects.toSorted((a, b) =>
    a.createdAt.localeCompare(b.createdAt)
  )) {
    const parents = folder.split('/').slice(0, -1)
    let label = name
    for (let count = 1; taken.has(label) && count <= parents.length; count++)
      label = `${name} (${parents.slice(-count).join('/')})`
    taken.add(label)
    names.set(id, label)
  }
  return names
}
