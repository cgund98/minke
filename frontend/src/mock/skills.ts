import type { Skill } from '../state/skills'

const skill = (
  name: string,
  group: Skill['group'],
  description: string,
  argumentHint?: string,
  more: Partial<Skill> = {}
): Skill => ({
  name,
  group,
  description,
  argumentHint,
  hasFile: true,
  available: true,
  problems: [],
  warnings: [],
  ...more
})

/** The skills of the sample data. Their files are not there, so a message cannot open them. */
export const SAMPLE_SKILLS: Skill[] = [
  skill(
    'add-endpoint',
    'project',
    'Adds an API route with its validation, tests and docs',
    'method and path'
  ),
  skill(
    'review-changes',
    'project',
    'Looks for bugs and missing tests in what changed since main',
    'what to look at most'
  ),
  skill(
    'write-migration',
    'project',
    'Writes a database migration, and the one that undoes it',
    'what should change',
    {
      source: '.minke/skills'
    }
  ),
  skill(
    'investigate',
    'yours',
    'Finds the cause of a problem before changing anything',
    'what goes wrong'
  ),
  skill(
    'plain-words',
    'yours',
    'Rewrites documents and messages in short, plain sentences',
    'file'
  ),
  skill(
    'write-tests',
    'yours',
    'Adds tests for what changed, in the style of those beside them',
    'files',
    {
      source: '~/.agents/skills',
      available: false
    }
  )
]
