import type { Attachment, ModelChoice, Sandbox } from './types'

/** What is in a message box. A class, so that the components it is handed to may change it. */
export class Draft {
  text = $state('')
  files = $state<Attachment[]>([])
  choice = $state.raw<ModelChoice>({ model: '', effort: '' })

  constructor(choice?: ModelChoice) {
    if (choice) this.choice = choice
  }
}

/** A session being set up on the new-session screen. Its project is in the address. */
export class NewSession {
  name = $state('')
  /** The source branch. Empty until the project's branches are known. */
  base = $state('')
  sandbox = $state<Sandbox>('Container')
  readonly draft: Draft

  constructor(choice?: ModelChoice) {
    this.draft = new Draft(choice)
  }
}
