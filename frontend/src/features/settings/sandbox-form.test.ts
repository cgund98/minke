import { beforeEach, expect, test } from 'vitest'
import { SampleWorkspace } from '../../mock/workspace.svelte'
import type { SandboxConfig, SandboxSettings } from '../../state/workspace.svelte'
import { fieldsFrom, SandboxForm, settingsFrom } from './sandbox-form.svelte'

const ALL: SandboxSettings = {
  image: 'app:1',
  imageArchive: '.minke/images/agent.tar',
  runtime: 'docker',
  memoryMb: 1024,
  cpus: 2,
  setup: ['make deps', 'if true; then\n  make seed\nfi'],
  copy: ['.env.local'],
  caches: ['~/.cache/app'],
  skills: ['~/.agents/skills', '.agents/skills'],
  env: { MODE: 'dev', TEXT: 'two\nlines ' }
}

/** Keeps one file, and refuses a change that is based on an older one. */
class Files extends SampleWorkspace {
  file: SandboxConfig = {
    path: '/work/.minke/sandbox.toml',
    exists: true,
    approved: true,
    revision: 'r1',
    settings: ALL,
    defaults: { runtime: 'docker', image: 'default:1', vmImage: 'vm:1', memoryMb: 4096, cpus: 2 },
    imageArchiveCommand: 'docker buildx build'
  }
  refusal = ''

  override sandboxConfig() {
    return this.file as never
  }

  override changeSandboxConfig(...args: unknown[]) {
    const [, seen, settings] = args as [string, SandboxConfig, SandboxSettings]
    if (seen.revision !== this.file.revision) return 'It has changed in the meantime.'
    if (this.refusal) return this.refusal
    this.file = { ...this.file, exists: true, revision: `${seen.revision}+`, settings }
    return this.file as never
  }
}

let files: Files
let form: SandboxForm

beforeEach(async () => {
  files = new Files()
  form = new SandboxForm(files, 'app')
  await form.load()
})

test('what was not touched stays as it is', () => {
  expect(settingsFrom(fieldsFrom(ALL))).toEqual(ALL)
  expect(form.isChanged).toBe(false)
})

test('empty fields leave the file, and get the default', async () => {
  form.fields.image = ' '
  form.fields.memoryMb = null
  form.fields.setup = ['', 'make']
  form.fields.env = [{ name: '', value: '' }]
  expect(form.isChanged).toBe(true)
  await form.save()
  expect(JSON.parse(JSON.stringify(files.file.settings))).toEqual({
    imageArchive: '.minke/images/agent.tar',
    runtime: 'docker',
    cpus: 2,
    setup: ['make'],
    copy: ['.env.local'],
    caches: ['~/.cache/app'],
    skills: ['~/.agents/skills', '.agents/skills']
  })
  expect(form.isChanged).toBe(false)
  expect(form.isSaved).toBe(true)
})

test('the defaults of all projects have a file of their own', async () => {
  const changed: SandboxSettings[] = []
  files.sandboxDefaults = () => ({ ...files.file, settings: { cpus: 4 } }) as never
  files.changeSandboxDefaults = ((seen: SandboxConfig, settings: SandboxSettings) => {
    changed.push(settings)
    return { ...seen, revision: 'd2', settings }
  }) as never
  form = new SandboxForm(files)
  await form.load()
  form.fields.runtime = 'host'
  await form.save()
  expect(changed).toEqual([expect.objectContaining({ cpus: 4, runtime: 'host' })])
  expect(form.isSaved).toBe(true)
  expect(files.file.revision).toBe('r1')
})

test('what is wrong with the path of Claude goes beside it, and it stays', async () => {
  files.sandboxDefaults = () => files.file as never
  files.changeSandboxDefaults = (() => ({ hostClaudePath: 'There is no file.' })) as never
  form = new SandboxForm(files)
  await form.load()
  form.fields.hostClaudePath = ' /gone/claude '
  expect(settingsFrom(form.fields).hostClaudePath).toBe('/gone/claude')
  await form.save()
  expect(form.pathProblem).toBe('There is no file.')
  expect(form.problem).toBe('')
  expect(form.isSaved).toBe(false)
  expect(form.fields.hostClaudePath).toBe(' /gone/claude ')
  form.discard()
  expect(form.pathProblem).toBe('')
  expect(form.fields.hostClaudePath).toBe('')
})

test('a second load does not overwrite what is typed after the first', async () => {
  const answers: (() => void)[] = []
  files.sandboxConfig = () =>
    new Promise((resolve) => answers.push(() => resolve(files.file))) as never
  const loads = [form.load(), form.load()]
  answers[0]!()
  await loads[0]
  form.fields.image = 'typed:1'
  answers[1]?.()
  await loads[1]
  expect(form.fields.image).toBe('typed:1')
})

test('a row that is added and left empty is no change', () => {
  form.fields.setup.push('')
  form.fields.env.push({ name: '', value: '' })
  expect(form.isChanged).toBe(false)
})

test('a refused change keeps what was typed', async () => {
  files.refusal = 'cpus has to be between 1 and 8.'
  form.fields.cpus = 99
  await form.save()
  expect(form.problem).toBe(files.refusal)
  expect(form.fields.cpus).toBe(99)
  expect(form.isSaved).toBe(false)
  form.discard()
  expect(form.fields.cpus).toBe(2)
})

test('two variables with one name are not merged silently', async () => {
  form.fields.env.push({ name: 'MODE ', value: 'prod' })
  await form.save()
  expect(form.problem).toContain('MODE')
  expect(files.file.revision).toBe('r1')
})

test('without changes of its own, it shows the newer file at once', async () => {
  files.file = { ...files.file, revision: 'r2', approved: false, settings: { image: 'theirs:1' } }
  files.approveSandboxConfig = () => 'It has changed in the meantime.'
  await form.approve()
  expect(form.config?.revision).toBe('r2')
  expect(form.problem).toBe('It has changed in the meantime.')
})

test('an edit by somebody else is not overwritten', async () => {
  files.file = { ...files.file, revision: 'r2', settings: { image: 'theirs:1' } }
  form.fields.image = 'mine:1'
  await form.save()
  expect(form.newer?.revision).toBe('r2')
  expect(files.file.settings.image).toBe('theirs:1')
  form.discard()
  expect(form.fields.image).toBe('theirs:1')
  expect(form.newer).toBeUndefined()
})

test('skills are kept in order, and an empty row is no skill', () => {
  const fields = fieldsFrom({ skills: ['~/a'] })
  fields.skills.push('  ', ' ~/b ')
  expect(settingsFrom(fields).skills).toEqual(['~/a', '~/b'])
  expect(settingsFrom(fieldsFrom({})).skills).toBeUndefined()
})

test('a refused path is shown beside its row, and nothing counts as saved', async () => {
  const workspace = new Files()
  const form = new SandboxForm(workspace, 'work')
  await form.load()
  workspace.changeSandboxConfig = () => ({ skills: { 1: '/ is a folder of Minke.' } }) as never
  await form.save()
  expect(form.skillProblems).toEqual({ 1: '/ is a folder of Minke.' })
  expect(form.isSaved).toBe(false)
  workspace.changeSandboxConfig = () => workspace.file as never
  await form.save()
  expect(form.skillProblems).toEqual({})
})

test('agent folders are kept in order, and an empty row is no folder', () => {
  const fields = fieldsFrom({ agents: ['~/a'] })
  fields.agents.push('  ', ' ~/b ')
  expect(settingsFrom(fields).agents).toEqual(['~/a', '~/b'])
  expect(settingsFrom(fieldsFrom({})).agents).toBeUndefined()
})

test('a refused agent folder is shown beside its row, apart from the skills', async () => {
  const workspace = new Files()
  const form = new SandboxForm(workspace, 'work')
  await form.load()
  workspace.changeSandboxConfig = () => ({ agents: { 0: '/ is a folder of Minke.' } }) as never
  await form.save()
  expect(form.agentProblems).toEqual({ 0: '/ is a folder of Minke.' })
  expect(form.skillProblems).toEqual({})
  expect(form.isSaved).toBe(false)
  workspace.changeSandboxConfig = () => workspace.file as never
  await form.save()
  expect(form.agentProblems).toEqual({})
})

test('notes on agent folders are shown beside the line that they are about', async () => {
  files.file = {
    ...files.file,
    agentNotes: [
      {
        entry: '~/team/agents',
        fromProject: true,
        message: 'Bad.md needs a name and a description in its frontmatter.'
      },
      { entry: '~/team/agents', fromProject: false, message: 'This folder was not found.' },
      { entry: '~/other', fromProject: true, message: 'Not for this line.' }
    ]
  }
  await form.load()
  expect(form.agentNotesOn('~/team/agents')).toEqual([
    'Bad.md needs a name and a description in its frontmatter.'
  ])
  expect(form.agentNotesOn('')).toEqual([])
  expect(form.agentNotesOn('~/nothing')).toEqual([])

  const mine = new SandboxForm(files, undefined)
  files.sandboxDefaults = () => Promise.resolve(files.file) as never
  await mine.load()
  expect(mine.agentNotesOn('~/team/agents')).toEqual(['This folder was not found.'])
})
