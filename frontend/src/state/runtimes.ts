// The words for what a session works in.

/** What runs a sandbox, as the API names it. */
type Runtime = string | undefined

/** "container" or "VM", for the middle of a sentence. */
export const isolationName = (runtime: Runtime): string =>
  runtime === 'microvm' ? 'VM' : 'container'

/** "a container", "a VM", or "this computer". */
export const placeName = (runtime: Runtime): string =>
  runtime === 'host' ? 'this computer' : `a ${isolationName(runtime)}`

/** For the start of a sentence. */
export const capitalized = (text: string): string => text.charAt(0).toUpperCase() + text.slice(1)
