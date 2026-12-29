import type {
  SettingProblems,
  SandboxConfig,
  SandboxSettings,
  Workspace
} from '../../state/workspace.svelte'
import type { SkillSource } from '../../state/skills'

/** The settings as fields. An empty one is not in the file, and has the default. */
export interface Fields {
  /** What new sessions work in. Empty is the default. */
  runtime: string
  image: string
  /** A file with an image, for VMs. */
  imageArchive: string
  memoryMb: number | null
  cpus: number | null
  setup: string[]
  copy: string[]
  caches: string[]
  /** The folders of skills that every session can use. */
  skills: string[]
  /** The folders of agent files that every session can use. */
  agents: string[]
  env: { name: string; value: string }[]
  /** Only of the person: where Claude's CLI is, for sessions on this computer. */
  hostClaudePath: string
}

export const fieldsFrom = (settings: SandboxSettings): Fields => ({
  runtime: settings.runtime ?? '',
  image: settings.image ?? '',
  imageArchive: settings.imageArchive ?? '',
  memoryMb: settings.memoryMb ?? null,
  cpus: settings.cpus ?? null,
  setup: [...(settings.setup ?? [])],
  copy: [...(settings.copy ?? [])],
  caches: [...(settings.caches ?? [])],
  skills: [...(settings.skills ?? [])],
  agents: [...(settings.agents ?? [])],
  env: Object.entries(settings.env ?? {}).map(([name, value]) => ({ name, value })),
  hostClaudePath: settings.hostClaudePath ?? ''
})

/** Rows that were added and left empty do not count. */
export function settingsFrom(fields: Fields): SandboxSettings {
  const list = (lines: string[]) => {
    const filled = lines.filter((line) => line.trim())
    return filled.length ? filled : undefined
  }
  const env = fields.env
    .map(({ name, value }) => [name.trim(), value] as const)
    .filter(([name, value]) => name || value)
  return {
    image: fields.image.trim() || undefined,
    imageArchive: fields.imageArchive.trim() || undefined,
    runtime: fields.runtime || undefined,
    memoryMb: fields.memoryMb ?? undefined,
    cpus: fields.cpus ?? undefined,
    setup: list(fields.setup),
    copy: list(fields.copy.map((name) => name.trim())),
    caches: list(fields.caches.map((name) => name.trim())),
    skills: list(fields.skills.map((name) => name.trim())),
    agents: list(fields.agents.map((name) => name.trim())),
    env: env.length ? Object.fromEntries(env) : undefined,
    hostClaudePath: fields.hostClaudePath.trim() || undefined
  }
}

/** The sandbox settings of a project, or the defaults of all, while the person edits them. */
export class SandboxForm {
  /** Nothing for the defaults. */
  readonly project: string | undefined
  /** As the file was when it was read. */
  config = $state.raw<SandboxConfig>()
  fields = $state<Fields>(fieldsFrom({}))
  /** Reading or writing. */
  busy = $state(false)
  problem = $state('')
  /** What is wrong with the path of Claude's CLI. */
  pathProblem = $state('')
  /** Why a path of skills was refused, by its place in the list. */
  skillProblems = $state<Record<number, string>>({})
  /** Why a path of agent files was refused, by its place in the list. */
  agentProblems = $state<Record<number, string>>({})
  /** The file as somebody else has changed it since. */
  newer = $state.raw<SandboxConfig>()
  isSaved = $state(false)
  readonly #workspace: Workspace

  constructor(workspace: Workspace, project?: string) {
    this.#workspace = workspace
    this.project = project
    this.#skills = project === undefined ? undefined : workspace.skillsOf(project)
  }

  readonly #skills?: SkillSource

  /** What a person should know about a path of skills that works, such as a folder with very many files. */
  notesOn(entry: string): string[] {
    if (!entry) return []
    return (this.#skills?.list ?? [])
      .filter(({ source }) => source === entry)
      .flatMap(({ warnings }) => warnings)
  }

  /** What a person should know about an agent folder that works only in part, such as a file that was skipped. */
  agentNotesOn(entry: string): string[] {
    if (!entry) return []
    // A project's page shows its own lines, and the user's page the user's.
    const own = this.project !== undefined
    return (this.config?.agentNotes ?? [])
      .filter((note) => note.entry === entry && note.fromProject === own)
      .map(({ message }) => message)
  }

  readonly isChanged = $derived.by(() => {
    if (!this.config) return false
    const before = settingsFrom(fieldsFrom(this.config.settings))
    return JSON.stringify(settingsFrom(this.fields)) !== JSON.stringify(before)
  })

  async load(): Promise<void> {
    // A second answer would overwrite what is typed after the first.
    if (this.busy) return
    this.busy = true
    const config = await this.#read()
    this.busy = false
    this.#skills?.refresh()
    if (config) this.#show(config)
    else this.problem = 'The settings could not be read.'
  }

  async save(): Promise<void> {
    const names = this.fields.env.map(({ name }) => name.trim()).filter(Boolean)
    const twice = names.find((name, index) => names.indexOf(name) !== index)
    if (twice) this.problem = `There are two variables called ${twice}.`
    else await this.#write(settingsFrom(this.fields))
  }

  /** Goes back to what the file says. */
  discard(): void {
    const config = this.newer ?? this.config
    if (config) this.#show(config)
  }

  async approve(): Promise<void> {
    if (this.config && this.project !== undefined)
      await this.#take(await this.#workspace.approveSandboxConfig(this.project, this.config))
  }

  /** Why this computer cannot run VMs, or nothing. */
  async whyNoVMs(): Promise<string> {
    return this.#workspace.whyUnavailable('microvm')
  }

  async #read(): Promise<SandboxConfig | undefined> {
    return this.project === undefined
      ? this.#workspace.sandboxDefaults()
      : this.#workspace.sandboxConfig(this.project)
  }

  async #write(settings: SandboxSettings): Promise<void> {
    if (!this.config || this.busy) return
    this.busy = true
    this.problem = this.pathProblem = ''
    this.skillProblems = {}
    this.agentProblems = {}
    await this.#take(
      this.project === undefined
        ? await this.#workspace.changeSandboxDefaults(this.config, settings)
        : await this.#workspace.changeSandboxConfig(this.project, this.config, settings)
    )
    this.isSaved =
      !this.problem &&
      !this.pathProblem &&
      !Object.keys(this.skillProblems).length &&
      !Object.keys(this.agentProblems).length &&
      !this.newer
    this.busy = false
  }

  async #take(answer: SandboxConfig | SettingProblems | string): Promise<void> {
    if (typeof answer !== 'string') {
      if ('revision' in answer) this.#show(answer)
      else {
        this.pathProblem = answer.hostClaudePath ?? ''
        this.skillProblems = answer.skills ?? {}
        this.agentProblems = answer.agents ?? {}
      }
      return
    }
    const now = await this.#read()
    if (now && now.revision !== this.config?.revision) {
      if (this.isChanged) {
        this.newer = now
        return
      }
      this.#show(now)
    }
    this.problem = answer
  }

  #show(config: SandboxConfig): void {
    this.config = config
    this.fields = fieldsFrom(config.settings)
    this.problem = this.pathProblem = ''
    this.skillProblems = {}
    this.agentProblems = {}
    this.newer = undefined
    this.isSaved = false
  }
}
