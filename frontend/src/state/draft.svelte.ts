import type { RuntimeChoice } from './runtimes'
import type { Skill } from './skills'
import type { ModelChoice } from './types'

/** The API has the same limit. Checked here too, so that nobody waits for a copy in vain. */
const MAX_BYTES = 100 * 1024 * 1024
const MAX_FILES = 100

/** Copies the files of a message box to where Claude can read them. */
export interface Copier {
  /** Returns what is wrong, or nothing. */
  copy: (file: DraftFile, signal: AbortSignal) => Promise<string>
  /** Deletes the copy, if there is one. */
  forget: (file: DraftFile) => void
}

/** A file that goes with the next message. */
export class DraftFile {
  readonly id = crypto.randomUUID()
  /** `waiting`: there is no session yet to copy it to. `refused`: it can never be sent. */
  state = $state<'waiting' | 'copying' | 'copied' | 'failed' | 'refused'>('waiting')
  /** Why it was not copied. */
  problem = $state('')
  readonly removed = new AbortController()

  constructor(
    readonly name: string,
    readonly content: File,
    refusal = ''
  ) {
    if (!refusal) return
    this.state = 'refused'
    this.problem = refusal
  }
}

/** What is in a message box. A class, so that the components it is handed to may change it. */
export class Draft {
  text = $state('')
  files = $state.raw<DraftFile[]>([])
  /** The skill that the next message asks for. Only one. */
  skill = $state.raw<Skill>()
  choice = $state.raw<ModelChoice>({ model: '', effort: '' })
  /** Nothing can be sent until every file is copied, or taken out. */
  readonly blocked = $derived(
    this.files.some(({ state }) => ['copying', 'failed', 'refused'].includes(state))
  )
  /** There is something to send. A skill alone is a message. */
  readonly empty = $derived(!this.text.trim() && !this.files.length && !this.skill)
  readonly #copier?: Copier
  /** One after another, so that they leave connections for everything else. */
  #copying: Promise<void> = Promise.resolve()

  constructor(choice?: ModelChoice, copier?: Copier) {
    if (choice) this.choice = choice
    this.#copier = copier
  }

  /** Adds files, and begins to copy them. Folders cannot be sent, but say so. */
  attach(files: File[], folders: string[] = []): void {
    const added = files.map((file) => {
      if (file.size > MAX_BYTES) return new DraftFile(file.name, file, 'larger than 100 MB')
      return new DraftFile(file.name, file)
    })
    for (const name of folders)
      added.push(new DraftFile(name, new File([], name), 'folders cannot be attached'))
    this.adopt(added)
  }

  /** Adds pictures from the clipboard, which all have the same name. */
  paste(files: File[], folders: string[] = []): void {
    const used = this.files.map(({ name }) => name)
    this.attach(
      files.map((file) => {
        if (file.name !== 'image.png') return file
        let name = 'Pasted image.png'
        for (let n = 2; used.includes(name); n++) name = `Pasted image ${n}.png`
        used.push(name)
        return new File([file], name, { type: file.type })
      }),
      folders
    )
  }

  /** Takes over files, such as those of another message box. */
  adopt(files: DraftFile[]): void {
    const room = Math.max(0, MAX_FILES - this.files.length)
    const fitting = files.map((file, index) =>
      index < room ? file : new DraftFile(file.name, file.content, 'more than 100 files')
    )
    this.files = [...this.files, ...fitting]
    for (const file of fitting) if (file.state === 'waiting') this.copy(file)
  }

  /** Copies a file, for the first time or again. */
  copy(file: DraftFile): void {
    const copier = this.#copier
    if (!copier) return
    file.state = 'copying'
    file.problem = ''
    const { signal } = file.removed
    this.#copying = this.#copying.then(async () => {
      if (signal.aborted) return
      const problem = await copier.copy(file, signal)
      file.problem = problem
      file.state = problem ? 'failed' : 'copied'
    })
  }

  /** Ends when no file is being copied any more. */
  async settled(): Promise<void> {
    let last: Promise<void>
    do await (last = this.#copying)
    while (last !== this.#copying) // Another one was added meanwhile.
  }

  remove(file: DraftFile): void {
    this.files = this.files.filter((other) => other !== file)
    file.removed.abort()
    if (file.state !== 'waiting' && file.state !== 'refused') this.#copier?.forget(file)
  }
}

/** A session being set up on the new-session screen. Its project is in the address. */
export class NewSession {
  name = $state('')
  /** It gets no worktree, and works in the project's own folder, on this computer. */
  inProject = $state(false)
  /** The source branch. Empty until the project's branches are known. */
  base = $state('')
  /** Where Claude works. Empty: where the project's settings say. */
  runtime = $state<RuntimeChoice | ''>('')
  readonly draft: Draft

  constructor(choice?: ModelChoice) {
    this.draft = new Draft(choice)
  }
}
