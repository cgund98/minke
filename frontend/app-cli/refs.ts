const NODE = /^\s*- (?:'(.*)|(.*))$/
const HEADER = /^(\w+)( "(?:[^"\\]|\\.)*")?(?: \[[^\]]*\])*? \[ref=(\w+)\]/

/**
 * Reads a snapshot of Playwright. Returns what each ref stands for, such as `button "Settings"`.
 * Refs in the text of the page do not count.
 */
export function readRefs(snapshot: string): Map<string, string> {
  const refs = new Map<string, string>()
  for (const line of snapshot.split('\n')) {
    const [, quoted, plain] = NODE.exec(line) ?? []
    // YAML quotes a line whose name has a colon, and doubles the quotes in it.
    const [, role, name = '', ref] = HEADER.exec(quoted?.replaceAll("''", "'") ?? plain ?? '') ?? []
    if (role && ref) refs.set(ref, role + name)
  }
  return refs
}
