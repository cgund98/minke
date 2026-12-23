// Sample projects and sessions, from minke-design/prototypes. Nothing here is real.
import { Draft } from '../state/draft.svelte'
import type {
  AgentPart,
  FeedbackItem,
  Message,
  RestingState,
  Session,
  SessionState
} from '../state/types'

const DAY = 86_400_000

const user = (text: string): Message => ({ kind: 'user', text, files: [] })
const agent = (...parts: (AgentPart | string)[]): Message => ({
  kind: 'agent',
  parts: parts.map((part) => (typeof part === 'string' ? { kind: 'text', text: part } : part))
})
const merged = (pr: number): RestingState => ({ kind: 'merged', pr })
const review = (pr: number): RestingState => ({ kind: 'review', pr })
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

type Row = [
  worktree: string,
  days: number,
  state: SessionState,
  asked: string,
  answered: string,
  more?: Partial<Session>
]

const rows = (now: number): Record<string, Row[]> => ({
  'harbor-api': [
    ['HAR-142', 0, edited(5, 173, 38), '', '', { messages: WEBHOOKS, tokens: 94 }],
    [
      'HAR-138',
      0.01,
      { kind: 'review', pr: 214, comments: 2 },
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
          { kind: 'feedback', pr: 216, items: FEEDBACK },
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
  sessions: Session[]
}

export function sample(now = Date.now()): Sample {
  const sessions = Object.entries(rows(now)).flatMap(([project, list]) =>
    list.map(([worktree, days, state, asked, answered, more]): Session => ({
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
      draft: new Draft(),
      ...more
    }))
  )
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
    sessions
  }
}
