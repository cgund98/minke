/** What a part of the code looks like. Most of it has no look: only what helps to find one's way does. */
export type Look = 'note' | 'string' | 'word' | 'value' | 'heading'
export interface Token {
  text: string
  look?: Look
}

/** The names that Shiki has for them, with how files that are in them end. */
const ENDINGS = {
  typescript: 'ts mts cts',
  tsx: 'tsx',
  javascript: 'js mjs cjs',
  jsx: 'jsx',
  svelte: 'svelte',
  vue: 'vue',
  html: 'html htm',
  css: 'css',
  scss: 'scss',
  json: 'json jsonc json5 webmanifest',
  yaml: 'yaml yml',
  toml: 'toml',
  markdown: 'md markdown',
  go: 'go',
  rust: 'rs',
  python: 'py pyi',
  ruby: 'rb rake gemspec',
  java: 'java',
  kotlin: 'kt kts',
  swift: 'swift',
  c: 'c h',
  cpp: 'cpp cc cxx hpp hh hxx',
  csharp: 'cs',
  php: 'php',
  sql: 'sql',
  shellscript: 'sh bash zsh ksh',
  docker: 'dockerfile containerfile',
  make: 'mk mak',
  graphql: 'graphql gql'
}

export type Language = keyof typeof ENDINGS
export const LANGUAGES = Object.keys(ENDINGS) as Language[]

const byEnding = new Map(
  LANGUAGES.flatMap((language) =>
    ENDINGS[language].split(' ').map((ending) => [ending, language] as const)
  )
)

/** Whole names of files, in lower case. */
const byName = new Map<string, Language>([
  ['dockerfile', 'docker'],
  ['containerfile', 'docker'],
  ['makefile', 'make'],
  ['gnumakefile', 'make'],
  ['gemfile', 'ruby'],
  ['rakefile', 'ruby'],
  ['cargo.lock', 'toml'],
  ['.bashrc', 'shellscript'],
  ['.zshrc', 'shellscript'],
  ['.profile', 'shellscript']
])

/** What people call them in Markdown, besides their names and endings. */
const byNickname = new Map<string, Language>([
  ['golang', 'go'],
  ['python3', 'python'],
  ['shell', 'shellscript'],
  ['c++', 'cpp'],
  ['c#', 'csharp'],
  ['makefile', 'make']
])

/** Nothing for a language that has no colors here. */
export function languageOf(path: string): Language | undefined {
  const name = path.split('/').pop()!.toLowerCase()
  const known = byName.get(name)
  if (known) return known
  if (/^(docker|container)file\./.test(name)) return 'docker'
  const dot = name.lastIndexOf('.')
  return dot < 0 ? undefined : byEnding.get(name.slice(dot + 1))
}

/** The language that a code block in Markdown names, such as `ts` or `rust,ignore`. */
export function languageNamed(info: string): Language | undefined {
  const name = /^[\w+#-]+/.exec(info.trim().toLowerCase())?.[0] ?? ''
  return LANGUAGES.find((each) => each === name) ?? byEnding.get(name) ?? byNickname.get(name)
}
