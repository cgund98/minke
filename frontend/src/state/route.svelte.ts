export type Page =
  { kind: 'home' } | { kind: 'new'; project: string } | { kind: 'session'; id: string }

/**
 * Which screen shows, kept in the address after the #, so that a reload and `make shot` can reach it:
 * `#/new/<project>`, `#/sessions/<project>/<worktree>`, and
 * `#/settings`, which a place in them can follow.
 */
export class Route {
  page = $state.raw<Page>({ kind: 'home' })
  /** Settings open over the page and leave it as it was. */
  settings = $state(false)
  /** Where they open. Empty is the first place. */
  settingsPlace = $state('')

  constructor() {
    this.#read()
  }

  /** Follows Back and Forward. Returns how to stop. */
  listen(): () => void {
    const read = () => this.#read()
    window.addEventListener('hashchange', read)
    return () => window.removeEventListener('hashchange', read)
  }

  openSession(id: string): void {
    this.#go(`#/sessions/${encode(id)}`)
  }

  openNew(project = ''): void {
    this.#go(`#/new/${encode(project)}`)
  }

  openSettings(place = ''): void {
    this.#go(place ? `#/settings/${encode(place)}` : '#/settings')
  }

  closeSettings(): void {
    const { page } = this
    if (page.kind === 'session') this.openSession(page.id)
    else if (page.kind === 'new') this.openNew(page.project)
    else this.#go('#/')
  }

  #go(hash: string): void {
    // hashchange comes later, and reads the same again.
    window.location.hash = hash
    this.#read()
  }

  #read(): void {
    const [name = '', ...rest] = window.location.hash.replace(/^#\/?/, '').split('/')
    this.settings = name === 'settings'
    const id = rest.map(decode).join('/')
    if (this.settings) {
      this.settingsPlace = id
      return
    }
    if (name === 'sessions' && id) this.page = { kind: 'session', id }
    else if (name === 'new') this.page = { kind: 'new', project: id }
    else this.page = { kind: 'home' }
  }
}

const encode = (path: string): string => path.split('/').map(encodeURIComponent).join('/')

function decode(part: string): string {
  try {
    return decodeURIComponent(part)
  } catch {
    return part // Typed by hand, with a stray %.
  }
}
