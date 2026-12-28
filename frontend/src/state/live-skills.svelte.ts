import type { Answer } from '../api/request'
import type { Skill, SkillSource } from './skills'

/** The skills that a screen offers, as the API listed them last. */
export class LiveSkills implements SkillSource {
  list = $state.raw<Skill[]>([])
  readonly #read: () => Promise<Answer<{ skills: Skill[] }>>
  #reads = 0

  constructor(read: () => Promise<Answer<{ skills: Skill[] }>>) {
    this.#read = read
  }

  /** Asks again. What was known stays until the answer comes, and if it fails. */
  refresh(): void {
    const read = ++this.#reads
    void this.#read().then(({ data }) => {
      if (data && read === this.#reads) this.list = data.skills
    })
  }
}
