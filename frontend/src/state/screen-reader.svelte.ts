const KEY = 'minke.screen-reader'

/**
 * Whether terminals can be read by a screen reader. No page can tell that one runs, and it cannot
 * always be on: xterm.js then loses text without a key, such as from the emoji picker.
 */
export class ScreenReader {
  on = $state(localStorage.getItem(KEY) === 'on')

  toggle(): void {
    this.on = !this.on
    if (this.on) localStorage.setItem(KEY, 'on')
    else localStorage.removeItem(KEY)
  }
}

/** One for the window. */
export const screenReader = new ScreenReader()
