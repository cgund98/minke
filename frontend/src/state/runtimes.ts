// The words for what a session works in.

/** What runs a sandbox, as the API names it. */
type Runtime = string | undefined

/** "container" or "VM", for the middle of a sentence. */
export const isolationName = (runtime: Runtime): string =>
  runtime === 'microvm' ? 'VM' : 'container'

/** "a container", "a VM", or "this computer". */
export const placeName = (runtime: Runtime): string =>
  runtime === 'host' ? 'this computer' : `a ${isolationName(runtime)}`

/** What a sandbox can run in, in the order of the menus. */
export const RUNTIMES = ['host', 'docker', 'microvm'] as const
export type RuntimeChoice = (typeof RUNTIMES)[number]

const LABELS: Record<string, string> = { host: 'Host', docker: 'Container', microvm: 'MicroVM' }

/** What it is called where one is chosen. In a sentence, use the names above. */
export const runtimeLabel = (runtime: Runtime): string => LABELS[runtime ?? ''] ?? LABELS.docker!

/** For the start of a sentence. */
export const capitalized = (text: string): string => text.charAt(0).toUpperCase() + text.slice(1)
