// What settings may hold, from minke-design. The list, defaults and wording are proposals, and
// nothing reads the values.
export interface Section {
  title: string
  rows: { label: string; value: string; hint?: string }[]
}

const SANDBOX: Section = {
  title: 'Sandbox',
  rows: [
    {
      label: 'Run sessions in',
      value: 'Container',
      hint: 'You can pick another when you start one.'
    },
    { label: 'Memory', value: '4 GB', hint: 'The most each session can use.' },
    { label: 'CPUs', value: '2' }
  ]
}

/** What a project has besides its sandbox. */
export const GIT: Section = {
  title: 'Git',
  rows: [
    { label: 'Commits', value: 'Keep each one' },
    {
      label: 'Merge with',
      value: 'Rebase',
      hint: 'You can pick another for each pull request.'
    },
    { label: 'Open pull requests as drafts', value: 'Off' }
  ]
}

export const SECTIONS: Section[] = [
  {
    title: 'General',
    rows: [
      { label: 'Text size', value: 'Medium' },
      { label: 'Open files in', value: 'Zed' },
      {
        label: 'Notify me when a session needs me',
        value: 'On',
        hint: 'Only while Minke is in the background.'
      }
    ]
  },
  SANDBOX,
  GIT
]

export const PROJECT_SECTIONS: Section[] = [
  {
    title: 'Setup',
    rows: [
      { label: 'Setup commands', value: 'None', hint: 'Run in the sandbox, one per line.' },
      {
        label: 'Files to copy',
        value: 'None',
        hint: 'Ignored files, such as .env.local, that a new worktree would lack.'
      }
    ]
  },
  SANDBOX,
  GIT
]
