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

export const SECTIONS: Section[] = [
  {
    title: 'General',
    rows: []
  },
  SANDBOX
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
  SANDBOX
]
