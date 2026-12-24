// Sample projects and sessions, from minke-design/prototypes. Nothing here is real.
import { Draft } from '../state/draft.svelte'
import { Environment } from '../state/environment.svelte'
import { Sidebar } from '../state/sidebar.svelte'
import type {
  AgentPart,
  Commit,
  FeedbackItem,
  Message,
  ReviewChecks,
  ReviewItem,
  RestingState,
  Sandbox,
  SampleSession,
  SessionState
} from '../state/types'
import {
  DELIVER,
  DOCS,
  FIXES,
  MIGRATION,
  REPLAY,
  RETRY,
  RETRY_TEST,
  unknownChanges
} from './changes'
import { newSha, SampleBranch, type Script } from './git'
import { CHOICE } from './rules'

const DAY = 86_400_000

const user = (text: string): Message => ({ kind: 'user', text, files: [] })
const agent = (...parts: (AgentPart | string)[]): Message => ({
  kind: 'agent',
  parts: parts.map((part) => (typeof part === 'string' ? { kind: 'text', text: part } : part))
})
const merged = (number: number): RestingState => ({ kind: 'merged', reference: `#${number}` })
const review = (number: number): RestingState => ({ kind: 'review', reference: `#${number}` })
const edited = (files: number, added: number, removed: number): RestingState => ({
  kind: 'uncommitted',
  files,
  added,
  removed
})

const WEBHOOKS: Message[] = [
  user(
    'Webhook deliveries that fail are dropped. Retry them with exponential backoff, five attempts at most, and record each attempt.'
  ),
  agent(
    {
      kind: 'activity',
      label: 'Read 9 files, searched 3 times',
      time: '24s',
      details: [
        { kind: 'note', text: 'Read 9 files' },
        { kind: 'note', text: 'Searched 3 times' }
      ]
    },
    "Deliveries are sent from `src/webhooks/deliver.ts`, and a failure is only logged. I'll add a `delivery_attempts` table, schedule retries from the existing job queue, and stop after five attempts.",
    {
      kind: 'list',
      items: [
        'Backoff: 30s, 2m, 10m, 1h, 6h',
        '4xx responses other than 408 and 429 are not retried',
        'Each attempt records status, duration and response code'
      ]
    },
    {
      kind: 'activity',
      label: 'Edited 4 files, ran 2 commands',
      time: '1m 47s',
      details: [
        { kind: 'file', path: 'src/webhooks/deliver.ts', changes: '+58 −21' },
        { kind: 'file', path: 'src/webhooks/retry.ts', changes: '+49 −0' },
        { kind: 'file', path: 'migrations/0042_delivery_attempts.sql', changes: '+18 −0' },
        { kind: 'file', path: 'test/webhooks/retry.test.ts', changes: '+17 −17' },
        { kind: 'command', text: 'pnpm migrate:dev' },
        { kind: 'command', text: 'pnpm test webhooks' }
      ]
    },
    'Failed deliveries now retry up to five times, and each attempt is recorded. All 31 webhook tests pass.',
    'One thing to decide: deliveries that failed before this change are not retried. I can add a one-off command for them.'
  ),
  user('Yes, add the command. Keep it dry-run by default.'),
  agent(
    'Added `pnpm replay-failed`. It lists what it would resend, and needs `--send` to act. 34 tests pass.'
  )
]

const FEEDBACK: FeedbackItem[] = [
  {
    kind: 'comment',
    from: 'priya-n',
    file: 'src/api/limits.ts',
    line: 42,
    text: 'Some clients share one key across services. Can the limit be set per key?'
  },
  {
    kind: 'check',
    from: 'lint',
    file: 'src/api/limits.ts',
    line: 57,
    text: 'Unexpected console statement (no-console)'
  }
]

const REVIEW: ReviewItem[] = [
  {
    id: '1',
    kind: 'comment',
    from: 'priya-n',
    when: '18m ago',
    file: 'src/index.ts',
    line: 42,
    text: 'A deleted customer gets an empty list here. Should that be a 404?'
  },
  {
    id: '2',
    kind: 'comment',
    from: 'tomasz-k',
    when: '6m ago',
    file: 'src/index.ts',
    line: 58,
    text: 'Can the page size be a parameter, with 50 as the default?'
  }
]

const WEBHOOK_REVIEW: ReviewItem[] = [
  {
    id: '1',
    kind: 'comment',
    from: 'priya-n',
    when: 'just now',
    file: 'src/webhooks/retry.ts',
    line: 11,
    text: 'Some endpoints send Retry-After with a 429. Can we wait that long when it is longer than our own delay?'
  },
  {
    id: '2',
    kind: 'comment',
    from: 'tomasz-k',
    when: 'just now',
    file: 'migrations/0042_delivery_attempts.sql',
    line: 3,
    text: 'nextAttempt looks rows up by event. This needs an index or it scans the table.'
  },
  {
    id: '3',
    kind: 'check',
    from: 'lint',
    when: 'just now',
    file: 'src/cli/replay-failed.ts',
    line: 10,
    text: 'Unexpected console statement (no-console)'
  }
]

const commit = (subject: string, files: number, added: number, removed: number): Commit => ({
  sha: newSha(),
  subject,
  body: '',
  files: unknownChanges(files, added, removed)
})

/** What will happen in some sessions. A new object each time, because it is used up. */
const scripts = (): Record<string, Script> => ({
  'harbor-api/HAR-142': {
    reply: { text: 'Added a Retries section to `docs/webhooks.md`.', files: [DOCS] },
    feedback: WEBHOOK_REVIEW,
    fix: {
      text: 'Retries now wait for `Retry-After` when it is longer than our delay, `delivery_attempts` has an index by event, and the command logs through the logger. 36 tests pass.',
      files: FIXES
    }
  },
  'harbor-api/HAR-138': {
    fix: {
      text: 'An unknown customer is now a 404, and `limit` sets the page size. 25 tests pass.',
      files: unknownChanges(2, 21, 6)
    }
  },
  'tidepool-web/TID-56': {
    theirs: { ...commit('Fix a typo in the chart labels', 1, 1, 1), by: 'priya-n' }
  },
  'tidepool-web/TID-55': {
    hook: 'src/index.ts\n  10:3  error  Unexpected console statement  no-console\n\n1 problem (1 error)'
  }
})

const PASSED: ReviewChecks = { running: 0, passed: 6, failed: 0 }

/** A branch that leaves its session in this state. */
function branchFor(name: string, asked: string, state: SessionState): SampleBranch {
  const branch = new SampleBranch(name.toLowerCase())
  const rest = 'next' in state ? state.next : state
  if (rest.kind === 'uncommitted')
    branch.files = unknownChanges(rest.files, rest.added, rest.removed)
  if (!['pushed', 'review', 'merged'].includes(rest.kind)) return branch
  branch.commits = [commit(`${name}: ${asked.split(/[.,?]/)[0]}`, 3, 64, 12)]
  branch.remote = branch.commits
  if ('reference' in rest)
    branch.review = {
      reference: rest.reference,
      host: 'GitHub',
      title: branch.commits[0]!.subject,
      draft: false,
      state: rest.kind === 'merged' ? 'merged' : 'open',
      awaited: true,
      checks: PASSED,
      items: rest.kind === 'review' && rest.comments ? REVIEW : []
    }
  return branch
}

function environmentFor(sandbox: Sandbox, state: SessionState): Environment {
  const environment = new Environment(sandbox)
  environment.since = '48m'
  if (state.kind === 'setup') environment.condition = 'setup'
  if (state.kind === 'broken') {
    environment.condition = state.problem === 'setup' ? 'failed' : 'crashed'
    environment.since = '4 minutes ago'
  }
  return environment
}

/** What sets some sessions apart beyond their state. */
function dress(sessions: SampleSession[]): void {
  const get = (id: string) => sessions.find((session) => session.id === id)!

  const webhooks = get('harbor-api/HAR-142')
  webhooks.branch.files = [DELIVER, RETRY, MIGRATION, RETRY_TEST, REPLAY]
  webhooks.environment.since = '2h 14m'
  webhooks.environment.terminal = [
    { kind: 'command', text: 'pnpm test webhooks' },
    { kind: 'output', text: ' RUN  v3.2.4 /work', look: 'dim' },
    { kind: 'output', text: ' ✓ test/webhooks/sign.test.ts (9 tests)', look: 'good' },
    { kind: 'output', text: ' ✓ test/webhooks/retry.test.ts (22 tests)', look: 'good' },
    { kind: 'output', text: '' },
    { kind: 'output', text: '      Tests  31 passed' },
    { kind: 'output', text: '   Duration  2.41s' },
    { kind: 'output', text: '' },
    { kind: 'command', text: 'pnpm dev' },
    { kind: 'output', text: '$ tsx watch src/server.ts', look: 'dim' },
    { kind: 'output', text: 'Listening on http://localhost:3000' },
    { kind: 'output', text: '^C', look: 'dim' }
  ]

  get('tidepool-web/reports-dark-theme').environment.ports = [{ inside: 5173, outside: 49213 }]

  const idle = get('tidepool-web/TID-60').environment
  idle.condition = 'stopped'
  idle.since = '3 hours ago'

  const three = get('tidepool-web/TID-57').branch
  three.commits = [
    commit('TID-57: Load charts when they scroll into view', 3, 70, 14),
    commit('TID-57: Keep the space of a chart that is loading', 1, 12, 3),
    commit('TID-57: Test the loading order', 1, 38, 0)
  ]

  const addressed = get('tidepool-web/TID-56').branch
  addressed.commits = [commit('TID-56: Show units on chart labels', 2, 33, 9)]
  addressed.remote = addressed.commits
  addressed.review = {
    reference: '#84',
    host: 'GitHub',
    title: 'TID-56: Show units on chart labels',
    draft: false,
    state: 'open',
    awaited: true,
    checks: PASSED,
    items: [{ ...REVIEW[1]!, text: 'Put a space before the unit.', when: '2h ago', sent: true }]
  }
}

type Row = [
  worktree: string,
  days: number,
  state: SessionState,
  asked: string,
  answered: string,
  more?: Partial<SampleSession>
]

const rows = (now: number): Record<string, Row[]> => ({
  'harbor-api': [
    ['HAR-142', 0, edited(5, 173, 38), '', '', { messages: WEBHOOKS, tokens: 94 }],
    [
      'HAR-138',
      0.01,
      { kind: 'review', reference: '#214', comments: 2 },
      "Add an endpoint that lists a customer's invoices, newest first, 50 to a page.",
      'Added `GET /invoices` with cursor paging. 22 tests pass.',
      { tokens: 288 }
    ],
    [
      'HAR-151',
      0.02,
      {
        kind: 'working',
        since: now - 372_000,
        activity: 'Editing `src/jobs/billing.ts`',
        next: edited(3, 82, 40)
      },
      'Split the billing job so one slow customer does not hold up the rest.',
      '',
      { sandbox: 'VM', tokens: 660 }
    ],
    [
      'HAR-147',
      0.03,
      {
        kind: 'approval',
        command: 'pnpm replay-failed --dry-run --since 7d',
        access: 'staging-db:5432',
        next: edited(4, 24, 6)
      },
      'Log the request ID on every line, including inside jobs.',
      "Jobs now carry the request ID of whatever queued them. I'd like to replay last week's failed jobs to check it."
    ],
    [
      'HAR-149',
      0.2,
      review(217),
      'Return 422 instead of 500 when a webhook URL is not valid.',
      'Invalid URLs now return 422 with the field that failed.'
    ],
    [
      'HAR-145',
      1.4,
      review(216),
      '',
      '',
      {
        messages: [
          user('Rate limit the public API by key, not by address.'),
          agent(
            'Limits now count per API key. Requests over the limit get a 429 with `Retry-After`.'
          ),
          {
            kind: 'feedback',
            text: 'Address this feedback on review #216',
            items: FEEDBACK
          },
          agent('Each key can now have its own limit, and the console statement is gone.')
        ]
      }
    ],
    [
      'HAR-140',
      2,
      merged(213),
      'Upgrade to Node 24 and fix whatever breaks.',
      'Upgraded. Two tests relied on the old date parser and are fixed.'
    ],
    [
      'HAR-139',
      3,
      merged(212),
      'Sign webhooks with a timestamp so an old one cannot be sent again.',
      'Signatures now cover the timestamp, and anything older than five minutes is refused.'
    ],
    [
      'HAR-133',
      5,
      merged(209),
      'Why are nightly exports slow since last week?',
      'A missing index on `exports.created_at`. With it, the export takes 40 seconds again.'
    ],
    [
      'HAR-131',
      6,
      { kind: 'pushed' },
      'Move the email templates out of the code.',
      'Templates are now files in `templates/email`.'
    ],
    [
      'HAR-124',
      9,
      { kind: 'idle' },
      'How does the job queue decide when to retry?',
      'It doubles the wait after each failure and stops after ten tries.'
    ],
    [
      'HAR-104',
      15,
      edited(6, 88, 31),
      'Move customer addresses into their own table.',
      'Before I write the migration: should old addresses be kept?'
    ],
    [
      'HAR-97',
      24,
      merged(188),
      'Payments sometimes fail with a timeout. Retry them, but never charge twice.',
      'Payment calls now retry three times with an idempotency key, so a retry cannot charge twice.'
    ],
    [
      'HAR-52',
      92,
      merged(131),
      'Send a webhook when an invoice is paid.',
      'Added `invoice.paid`. Failed deliveries are only logged for now.',
      { archived: true }
    ]
  ],
  'tidepool-web': [
    [
      'TID-60',
      0.13,
      merged(87),
      'Keep the filters on the reports page when someone goes back to it.',
      'Filters now live in the address, so Back and shared links keep them.',
      { tokens: 430 }
    ],
    [
      'reports-dark-theme',
      1,
      edited(3, 61, 12),
      'Give the reports page a dark theme. Reuse the colors from settings.',
      'The page now follows the theme. Charts still use their light colors.'
    ],
    [
      'TID-58',
      2,
      review(86),
      'Tables jump when they load. Keep their height.',
      'Tables keep the height of the last page while loading.'
    ],
    [
      'TID-57',
      2.5,
      { kind: 'committed', commits: 3 },
      'Load the charts only when they scroll into view.',
      'Charts now load when they come into view, and keep their space until then.'
    ],
    [
      'TID-56',
      2.6,
      edited(2, 14, 5),
      'Address the comment about units on the chart labels.',
      'Labels now have a space before the unit.'
    ],
    [
      'TID-55',
      3,
      edited(2, 26, 8),
      'Remember which columns someone hid.',
      'Hidden columns are kept for each report.'
    ],
    ['TID-53', 4, { kind: 'broken', problem: 'setup' }, 'Try the new charting library.', ''],
    [
      'TID-51',
      5,
      { kind: 'broken', problem: 'memory' },
      'Build the reports page for production and find what makes it large.',
      '',
      { sandbox: 'VM' }
    ]
  ],
  fieldnotes: [
    [
      'FLD-12',
      0,
      { kind: 'setup', since: now - 6_000 },
      'Search notes by tag as well as by title.',
      ''
    ]
  ]
})

export interface Sample {
  projects: string[]
  sessions: SampleSession[]
  /** By session. */
  scripts: Record<string, Script>
}

export function sample(now = Date.now()): Sample {
  const sessions = Object.entries(rows(now)).flatMap(([project, list]) =>
    list.map(([worktree, days, state, asked, answered, more]): SampleSession => ({
      id: `${project}/${worktree}`,
      project,
      worktree,
      name: worktree,
      sandbox: 'Container',
      state,
      archived: false,
      updatedAt: now - days * DAY,
      messages: [user(asked), ...(answered ? [agent(answered)] : [])],
      tokens: 40 + asked.length,
      draft: new Draft(CHOICE),
      branch: branchFor(worktree, asked, state),
      environment: environmentFor(more?.sandbox ?? 'Container', state),
      sidebar: new Sidebar(),
      ...more
    }))
  )
  dress(sessions)
  return {
    // Every project Minke knows. The navbar lists only those with sessions.
    projects: [
      'harbor-api',
      'tidepool-web',
      'fieldnotes',
      'docs-site',
      'kelp-infra',
      'minnow-cli',
      'salt-marsh'
    ],
    sessions,
    scripts: scripts()
  }
}
