import type { Schemas } from '../api/events'

/** A skill that a message can ask for. */
export type Skill = Schemas['Skill']

/** Where the composer gets skills from, and when to ask again. */
export interface SkillSource {
  readonly list: Skill[]
  /** Asks the API again. The composer does it while its list is open. */
  refresh: () => void
}

/** The name of a group, in the order they are shown. */
export const GROUPS: { id: Skill['group']; label: string }[] = [
  { id: 'project', label: 'This project' },
  { id: 'yours', label: 'Yours' }
]

/** Without words: all, a group after another. With words: names that start with them, names that hold them, then descriptions. */
export function findSkills(skills: Skill[], words: string): Skill[] {
  const wanted = words.trim().toLowerCase()
  if (!wanted) return GROUPS.flatMap(({ id }) => skills.filter(({ group }) => group === id))
  const rank = ({ name, description = '' }: Skill) => {
    if (name.toLowerCase().startsWith(wanted)) return 0
    if (name.toLowerCase().includes(wanted)) return 1
    return description.toLowerCase().includes(wanted) ? 2 : 3
  }
  return skills
    .map((skill, index) => ({ skill, index, rank: rank(skill) }))
    .filter(({ rank }) => rank < 3)
    .sort((a, b) => a.rank - b.rank || a.index - b.index)
    .map(({ skill }) => skill)
}

/** The words of a message box that begins with a slash and a name, and what follows. */
export function slashed(text: string): { name: string; rest?: string } | undefined {
  const found = /^\/([^\s/]*)(?:\s([\s\S]*))?$/.exec(text)
  return found ? { name: found[1]!, rest: found[2] } : undefined
}

/** What to write after the skill: the file's own hint, as written. */
export function hintOf(skill: Skill | undefined): string {
  if (!skill) return 'Message Claude…'
  return skill.argumentHint ? skill.argumentHint : 'Add anything Claude should know'
}
