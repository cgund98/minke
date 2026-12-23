/** The colors are in styles/tokens.css, for Umber, and styles/palettes.css. */
export const PALETTES = ['Umber', 'Deep water', 'Graphite', 'Krill', 'Fog', 'Countershade'] as const
export type Palette = (typeof PALETTES)[number]

const KEY = 'minke.palette'

/** The name a palette has in the styles. */
export const slug = (palette: Palette): string => palette.toLowerCase().replace(' ', '-')

/** The colors of the window. Kept in the browser's storage until settings have an API. */
export class Theme {
  palette = $state<Palette>('Umber')

  constructor() {
    const saved = localStorage.getItem(KEY)
    this.#show(PALETTES.find((palette) => palette === saved) ?? 'Umber')
  }

  use(palette: Palette): void {
    localStorage.setItem(KEY, palette)
    this.#show(palette)
  }

  #show(palette: Palette): void {
    this.palette = palette
    document.documentElement.dataset.palette = slug(palette)
  }
}

/** One for the window. Importing it sets the colors, before anything is drawn. */
export const theme = new Theme()
