#!/usr/bin/env node
// Checks what Zensical cannot: the book, the AGENTS.md files, and README.md against the
// repository. What it checks, and why, is in docs/guides/documentation.md.
import { existsSync, readFileSync, readdirSync } from 'node:fs'
import { dirname, join, relative, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

const root = resolve(process.argv[2] ?? join(dirname(fileURLToPath(import.meta.url)), '..'))
const src = join(root, 'docs')
const problems = []

const book = readdirSync(src, { recursive: true })
  .filter((name) => name.endsWith('.md'))
  .map((name) => join(src, name))
const loose = ['AGENTS.md', 'backend/AGENTS.md', 'frontend/AGENTS.md', 'README.md']
// In docs/, and not on the site: zensical.toml leaves it out.
const roadmap = join(src, 'roadmap.md')
const pages = [...book, ...loose.map((name) => join(root, name))]

const makefile = readFileSync(join(root, 'Makefile'), 'utf8')
const targets = new Set([...makefile.matchAll(/^([a-z][\w-]*):/gm)].map((match) => match[1]))
const nav = readFileSync(join(root, 'zensical.toml'), 'utf8')
const listed = new Set([...nav.matchAll(/"([^"\s]+\.md)"/g)].map((match) => match[1]))
const place = /^(index|(concepts|tutorials|guides|reference\/[\w-]+)\/[\w-]+)\.md$/
const rootFolders = /^(\.github|backend|docs|frontend|openapi|scripts)\//

for (const page of pages) {
  const text = readFileSync(page, 'utf8')
  const onSite = page.startsWith(src) && page !== roadmap
  if (onSite) {
    const name = relative(src, page)
    const module = name.split('/')[0]
    if (!place.test(name)) report(page, 0, 'is not directly in one of the four modules, or in a group of the reference')
    if (!listed.has(name)) report(page, 0, 'is not in the nav of zensical.toml')
    if (module === 'reference' && !/^## Verification$/m.test(text))
      report(page, 0, 'has no "## Verification" section')
  }

  let fenced = false
  text.split('\n').forEach((line, index) => {
    if (/^\s*```/.test(line)) {
      fenced = !fenced
      return
    }
    for (const [, target] of line.matchAll(/`?make ([a-z][\w-]*)/g)) {
      // Prose such as "make sure" is not a command; code is.
      const isCode = fenced || line.includes(`\`make ${target}`)
      if (isCode && !targets.has(target)) report(page, index, `make ${target} does not exist`)
    }
    if (fenced) return
    if (/\(planned\)|^Status: (partly|planned)/i.test(line))
      report(page, index, 'describes unbuilt work; its spec belongs in scratch/')

    // Zensical checks the links between the site's pages.
    const links = onSite ? '' : line
    // A picture that follows the reader's theme needs HTML.
    for (const [, inMarkdown, inHtml] of links
      .replace(/`[^`]*`/g, '')
      .matchAll(/\]\(([^)\s]+)\)|\b(?:src|srcset|href)="([^"\s]+)"/g)) {
      const link = inMarkdown ?? inHtml
      const [path] = link.split('#')
      if (!path || /^[a-z]+:/.test(path)) continue
      if (!existsSync(resolve(dirname(page), path))) report(page, index, `broken link: ${link}`)
    }
    for (const [, code] of line.matchAll(/`([^`]+)`/g)) {
      if (!rootFolders.test(code) || /[\s<>*{}$…]/.test(code)) continue
      if (generated(code)) continue
      if (!existsSync(join(root, code))) report(page, index, `${code} does not exist`)
    }
  })
}

if (problems.length > 0) {
  console.error(problems.join('\n'))
  console.error(`\n${problems.length} problem(s) in the docs.`)
  process.exit(1)
}
console.log(`Docs: ${pages.length} pages, no problems.`)

/** Folders that exist only after a command has run. */
function generated(path) {
  return /^frontend\/(dist|playwright-report|test-results)\b/.test(path)
}

function report(page, index, message) {
  problems.push(`${relative(root, page)}${index ? `:${index + 1}` : ''}: ${message}`)
}
