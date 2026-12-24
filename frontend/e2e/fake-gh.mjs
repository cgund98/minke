#!/usr/bin/env node
// Stands in for GitHub's CLI. MINKE_FAKE_GH names a file with what GitHub has, which github.ts
// writes. It says as little as Minke needs.
import { execFileSync } from 'node:child_process'
import { existsSync, readFileSync, renameSync, writeFileSync } from 'node:fs'

const path = process.env.MINKE_FAKE_GH
const hub = existsSync(path) ? JSON.parse(readFileSync(path, 'utf8')) : { signedOut: true }
const args = process.argv.slice(2)
const what = args.join(' ')
if (hub.signedOut) process.exit(4)

const commitOf = (branch) =>
  execFileSync('git', ['-C', hub.origin, 'rev-parse', branch], { encoding: 'utf8' }).trim()
const headOf = (review) =>
  review && {
    ...review,
    headRefOid: commitOf(review.headRefName),
    baseRef: { target: { oid: commitOf(review.baseRefName) } }
  }

function answer(input) {
  if (what.startsWith('api graphql')) {
    const review = headOf(hub.review)
    const repository = input.query.includes('viewer')
      ? { isFork: false, pullRequest: review }
      : { isFork: false, b0: { nodes: review ? [review] : [] }, n0: review }
    return { viewer: { login: 'me' }, rateLimit: { remaining: 5000 }, repository }
  }
  if (what.includes('POST repos/acme/app/pulls ')) {
    hub.review = {
      number: 12,
      title: input.title,
      body: input.body,
      url: 'https://github.com/acme/app/pull/12',
      isDraft: input.draft,
      state: 'OPEN',
      baseRefName: input.base,
      headRefName: input.head
    }
    return { number: 12 }
  }
  if (what.includes('PATCH repos/acme/app/pulls/12 ')) {
    hub.review.baseRefName = input.base
    return {}
  }
  throw new Error(`fake-gh.mjs does not know: ${what}`)
}

const text = what.includes('--input') ? readFileSync(0, 'utf8') : ''
const result = answer(text ? JSON.parse(text) : {})
if (what.startsWith('api graphql')) console.log(JSON.stringify({ data: result }))
else {
  // In one step, as another gh may read it now.
  writeFileSync(`${path}.${process.pid}`, JSON.stringify(hub))
  renameSync(`${path}.${process.pid}`, path)
  console.log(JSON.stringify(result))
}
