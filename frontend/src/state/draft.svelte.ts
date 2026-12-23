import type { Attachment, ModelChoice, Sandbox } from './types'

/** What is in a message box. A class, so that the components it is handed to may change it. */
export class Draft {
  text = $state('')
  files = $state<Attachment[]>([])
  choice = $state.raw<ModelChoice>({ model: 'Opus 5.6', effort: 'Medium' })
}

/** A session being set up on the new-session screen. Its project is in the address. */
export class NewSession {
  name = $state('')
  base = $state('main')
  sandbox = $state<Sandbox>('Container')
  draft = new Draft()
}
