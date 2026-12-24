// Sample tool calls with their input and output, from
// minke-visual-design/prototypes/session/tool-calls. They stand in for what the API reads from the
// CLI's record. Nothing here has run.
import type { Schemas } from '../api/events'
import type { Call, CallDetail, CallKind } from '../state/calls'
import type { AgentPart } from '../state/types'
import { SOURCES } from './sources'

interface SampleCall {
  kind: CallKind
  name: string
  title: string
  description?: string
  path?: string
  input: Record<string, unknown>
  /** Nothing while it runs. */
  result?: Schemas['ChatResult']
  /** In seconds. */
  time: number
  /** How many seconds ago it began, if it still runs. */
  ago?: number
  /** A person was asked first. */
  allowed?: boolean
  /** What a subagent did. */
  calls?: SampleCall[]
}
type More = Partial<Pick<SampleCall, 'time' | 'ago' | 'allowed'>>

const details = new Map<string, CallDetail>()
const inner = new Map<string, Call[]>()

export const detailOf = ({ key }: Call): CallDetail | undefined => details.get(key)
export const innerOf = ({ key }: Call): Call[] | undefined => inner.get(key)

/** The calls that were sent or have returned a text. */
export function keysWith(text: string): string[] {
  const holds = ({ input, result }: CallDetail) =>
    `${input}\n${result?.output ?? ''}`.toLowerCase().includes(text.toLowerCase())
  return [...details].filter(([, detail]) => holds(detail)).map(([key]) => key)
}

/** When the first sample call began. */
const START = Date.now() - 20 * 60_000

/** A part of a message with these calls, one after another. */
export function calls(id: string, list: SampleCall[]): AgentPart {
  const all = made(id, list, START)
  return { kind: 'calls', key: all[0]!.key, calls: all }
}

function made(id: string, list: SampleCall[], from: number, inside?: string): Call[] {
  let at = from
  return list.map((sample, index): Call => {
    const { kind, name, title, description = '', path, input, result, time, ago, allowed } = sample
    const key = `${id}-${index}`
    const began = ago ? Date.now() - ago * 1000 : at
    at += Math.ceil(time + 1) * 1000
    details.set(key, { input: JSON.stringify(input), result })
    if (sample.calls) inner.set(key, made(key, sample.calls, began, key))
    return {
      key,
      inside,
      kind,
      name,
      title,
      description,
      path,
      state: result ? (result.failed ? 'failed' : 'done') : 'running',
      at: began,
      endedAt: result && began + time * 1000,
      decision: allowed ? 'allow_once' : undefined,
      result
    }
  })
}

const lines = (text: string) => text.replace(/^\n/, '').split('\n')
/** A sample file as it was, or as it is now. */
const without = (sign: string) => (path: string) =>
  SOURCES[path]!.slice(1)
    .split('\n')
    .filter((line) => !line.startsWith(sign))
    .map((line) => line.slice(1))
    .join('\n')
const before = without('+')
const after = without('-')

const FILES: Record<string, string> = {
  'src/jobs/queue.ts': `import { PgBoss } from "./boss";

const boss = new PgBoss(process.env.DATABASE_URL);

type Job<T> = { name: string; run: (data: T) => Promise<void> };

export const queue = {
  async register<T>(job: Job<T>) {
    await boss.work(job.name, ({ data }) => job.run(data));
  },
  // delay is in milliseconds. Jobs survive a restart.
  async schedule(name: string, data: unknown, delay = 0) {
    await boss.send(name, data, { startAfter: delay / 1000 });
  },
  close: () => boss.stop(),
};`,
  'migrations/0041_webhook_secrets.sql': `alter table endpoints
  add column secret_next text,
  add column secret_rotated_at timestamptz;

-- Both secrets are accepted until the owner ends the rotation.`,
  'package.json': `{
  "name": "harbor-api",
  "version": "1.8.0",
  "type": "module",
  "scripts": {
    "dev": "tsx watch src/server.ts",
    "test": "vitest run",
    "lint": "eslint .",
    "migrate:dev": "tsx src/db/migrate.ts",
    "replay-failed": "tsx src/cli/replay-failed.ts"
  }
}`,
  'test/webhooks/sign.test.ts': `import { describe, expect, it } from "vitest";
import { sign } from "../../src/webhooks/sign";
import { endpoint, event } from "../fixtures";

describe("sign", () => {
  it("signs the exact body that is sent", () => {
    const { body, signature } = sign(event, endpoint);
    expect(signature).toBe(hmac(body, endpoint.secret));
  });
  // Eight more, one for each kind of event.
});`,
  'test/webhooks/retry.test.ts': `import { beforeEach, describe, expect, it, vi } from "vitest";
import { deliver } from "../../src/webhooks/deliver";
import { logger } from "../../src/logger";
import { answering, endpoint, event, failing } from "../fixtures";

beforeEach(() => vi.spyOn(logger, "warn"));

describe("failed deliveries", () => {
  it("logs and drops the event", async () => {
    await deliver(event, failing);
    expect(logger.warn).toHaveBeenCalledOnce();
  });
});`,
  'src/server.ts': `import { queue } from "./jobs/queue";
import { app } from "./app";

app.listen(3000, () => console.log("Listening on http://localhost:3000"));`
}
const MIGRATION = `create table delivery_attempts (
  id           bigserial primary key,
  event_id     uuid not null references webhook_events (id),
  endpoint_id  uuid not null references endpoints (id),
  number       smallint not null,
  status       smallint,
  duration_ms  integer,
  attempted_at timestamptz not null default now()
);

-- The next attempt number is read from the last one.
create unique index delivery_attempts_number
  on delivery_attempts (event_id, endpoint_id, number);

-- Finds deliveries that used up every attempt.
create index delivery_attempts_failed
  on delivery_attempts (attempted_at desc)
  where number = 5;`
const REPLAY = `// Lists deliveries that used up every attempt. Sends them again only with --send.
import { parseArgs } from "node:util";
import { queue } from "../jobs/queue";
import { failedDeliveries } from "../webhooks/retry";

const { values } = parseArgs({
  options: {
    send: { type: "boolean", default: false },
    since: { type: "string", default: "7d" },
  },
});

const failed = await failedDeliveries({ since: values.since });
if (!failed.length) {
  console.log("Nothing failed since", values.since);
  process.exit(0);
}

for (const delivery of failed) {
  console.log(delivery.id, delivery.endpoint.url);
  if (values.send) await queue.schedule("webhook.retry", delivery);
}

if (values.send) {
  console.log("Scheduled again:", failed.length);
} else {
  console.log("Would send again:", failed.length, "Add --send to do it.");
}

// The queue keeps its connection open.
await queue.close();`

const NAMES = [
  'records an attempt that worked',
  'records an attempt that failed',
  'records how long it took',
  'stores no status when nothing answered',
  'numbers attempts from 1',
  'counts attempts for each endpoint',
  'schedules the first retry in 30s',
  'schedules the second in 2m',
  'schedules the third in 10m',
  'schedules the fourth in 1h',
  'stops after five attempts',
  'retries a 500',
  'retries a 503',
  'retries a 408',
  'retries a 429',
  'does not retry a 400',
  'does not retry a 404',
  'does not retry a 410',
  'skips an endpoint that was removed',
  'skips an endpoint that was disabled',
  'sends the latest endpoint address',
  'signs every attempt again'
]
const log = (n: number) =>
  Array.from(
    { length: n },
    (_, i) =>
      `[queue] webhook.retry evt_01HF attempt ${i + 2} in ${['30s', '2m', '10m', '1h', '6h'][i]}`
  ).join('\n')
const HEAD = '\n> harbor-api@1.8.0 test /work\n> vitest run webhooks\n\n RUN  v3.2.4 /work\n'
const run = (bad: boolean, extra = 0) => {
  const total = 31 + extra,
    all = [
      ...NAMES,
      ...[
        'lists without sending',
        'sends with --send',
        'keeps to --since',
        'waits for Retry-After',
        'ignores a shorter Retry-After'
      ].slice(0, extra)
    ]
  return `${HEAD}
stdout | test/webhooks/retry.test.ts > failed deliveries > stops after five attempts
${log(bad ? 5 : 4)}

 ✓ test/webhooks/sign.test.ts (9 tests) 14ms
 ${bad ? '❯' : '✓'} test/webhooks/retry.test.ts (${total - 9} tests${bad ? ' | 1 failed' : ''}) 1910ms
${all.map((name, i) => `   ${bad && i === 10 ? '×' : '✓'} failed deliveries > ${name} ${12 + ((i * 37) % 80)}ms${bad && i === 10 ? '\n     → expected [ …(6) ] to have a length of 5 but got 6' : ''}`).join('\n')}
${
  bad
    ? `
⎯⎯⎯⎯⎯⎯⎯ Failed Tests 1 ⎯⎯⎯⎯⎯⎯⎯

 FAIL  test/webhooks/retry.test.ts > failed deliveries > stops after five attempts
AssertionError: expected [ …(6) ] to have a length of 5 but got 6

- Expected
+ Received

- 5
+ 6

 ❯ test/webhooks/retry.test.ts:11:40
      9|   it("stops after five attempts", async () => {
     10|     await deliverUntilDone(event, failing);
     11|     expect(await attemptsFor(event)).toHaveLength(5);
       |                                      ^
     12|   });
`
    : ''
}
 Test Files  ${bad ? '1 failed | 1 passed (2)' : '2 passed (2)'}
      Tests  ${bad ? '1 failed | 30 passed (31)' : `${total} passed (${total})`}
   Duration  2.${bad ? 63 : 41}s${bad ? '\n\n ELIFECYCLE  Test failed. See above for more details.' : ''}`
}

const ADD_IMPORT = String.raw`python3 - <<'EOF'
import re
from pathlib import Path

IMPORT = 'import { problem } from "../problem";\n'
OLD = re.compile(r'c\.json\(\{\s*message:\s*"([^"]+)"\s*\},\s*(\d{3})\)')

changed, skipped = [], []

for path in sorted(Path("src/routes").glob("*.ts")):
    text = path.read_text()
    if IMPORT in text:
        skipped.append(path)
        continue

    # Any that were missed by hand, with their own words kept as the title.
    text, count = OLD.subn(r'problem(c, \2, "\1")', text)

    # The import goes after the last one that is already there.
    lines = text.splitlines(keepends=True)
    last = max(i for i, line in enumerate(lines) if line.startswith("import "))
    lines.insert(last + 1, IMPORT)

    path.write_text("".join(lines))
    changed.append((path, count))

for path, count in changed:
    print(f"{path}: import added, {count} replaced")

print(f"\n{len(changed)} files changed, {len(skipped)} skipped")

if not changed:
    raise SystemExit("Nothing to change. Is this the right folder?")
EOF`
const FIND_OLD = String.raw`grep -rnE 'c\.json\(\{ *(message|error):' src test --include='*.ts' --exclude-dir=node_modules --exclude='*.snap' | grep -vE 'src/problem\.ts|test/fixtures/' | awk -F: '{ print $1 }' | sort | uniq -c | sort -rn | head -40`
const CHECK_DELAYS = String.raw`node --import tsx --input-type=module <<'EOF'
import { createServer } from "node:http";
import { db } from "./src/db";
import { deliver } from "./src/webhooks/deliver";
import { backoff, MAX_ATTEMPTS } from "./src/webhooks/retry";

// An endpoint that always answers 503.
const server = createServer((_, res) => res.writeHead(503).end()).listen(4010);
const endpoint = await db.endpoints.create({ url: "http://localhost:4010", secret: "test" });
const event = await db.events.create({ type: "invoice.paid", data: { invoice: "inv_204" } });

for (let attempt = 1; attempt <= MAX_ATTEMPTS; attempt++) {
  const { status } = await deliver(event, endpoint);
  const next = attempt < MAX_ATTEMPTS ? backoff(attempt) / 1000 + "s" : "none";
  console.log("attempt", attempt, "status", status, "next in", next);
}

const rows = await db.deliveryAttempts.count({ event_id: event.id });
console.log("rows recorded:", rows);

await db.events.delete(event.id);
await db.endpoints.delete(endpoint.id);
server.close();
EOF`

const WORK = '/work'

const Read = (path: string, text = FILES[path]!): SampleCall => ({
  kind: 'read',
  name: 'Read',
  title: path,
  path,
  input: { file_path: `${WORK}/${path}` },
  result: { output: text, lines: lines(text).length, excerpt: { first: 1, text } },
  time: 0.2
})
const Grep = (pattern: string, path: string, output: string): SampleCall => ({
  kind: 'search',
  name: 'Grep',
  title: pattern,
  input: { pattern, path, output_mode: 'content', '-n': true },
  result: { output, lines: lines(output).length },
  time: 0.2
})
const Write = (path: string, content: string): SampleCall => {
  const added = lines(content).map((line) => `+${line}`)
  return {
    kind: 'edit',
    name: 'Write',
    title: path,
    path,
    input: { file_path: `${WORK}/${path}`, content },
    result: {
      output: `File created successfully at: ${WORK}/${path}`,
      created: true,
      added: added.length,
      patch: [{ before: 1, after: 1, lines: added }]
    },
    time: 0.2
  }
}
const Edit = (
  path: string,
  diff: string[],
  from = 1,
  counts?: { added: number; removed: number }
): SampleCall => {
  const count = (sign: string) => diff.filter((line) => line.startsWith(sign)).length
  const text = (without: string) =>
    diff
      .filter((line) => !line.startsWith(without))
      .map((line) => line.slice(1))
      .join('\n')
  return {
    kind: 'edit',
    name: 'Edit',
    title: path,
    path,
    input: { file_path: `${WORK}/${path}`, old_string: text('+'), new_string: text('-') },
    result: {
      output: `The file ${WORK}/${path} has been updated.`,
      added: count('+'),
      removed: count('-'),
      ...counts,
      patch: [{ before: from, after: from, lines: diff }]
    },
    time: 0.2
  }
}
/** Without an output, it still runs. */
const Bash = (
  command: string,
  description: string,
  output?: string,
  { exit, ...more }: More & { exit?: number } = {}
): SampleCall => ({
  kind: 'command',
  name: 'Bash',
  title: command,
  description,
  input: { command, description },
  result:
    output === undefined
      ? undefined
      : { output, ...(exit ? { failed: true, exitCode: exit } : {}) },
  time: 0.2,
  ...more
})
const Agent = (
  input: { description: string; prompt: string; subagent_type: string },
  { calls, out, time }: { calls: SampleCall[]; out: string; time: number }
): SampleCall => ({
  kind: 'agent',
  name: 'Agent',
  title: input.description,
  input,
  result: { output: out, calls: calls.length },
  calls,
  time
})

export const LOOKED = [
  Grep(
    'webhook failed',
    'src',
    'src/webhooks/deliver.ts:27:  if (!response.ok) logger.warn("webhook failed", { event: event.id });\nsrc/webhooks/deliver.ts:38:      logger.warn("webhook failed", { event: event.id, error });'
  ),
  Read('src/webhooks/deliver.ts', before('src/webhooks/deliver.ts')),
  Read('src/webhooks/sign.ts', after('src/webhooks/sign.ts')),
  Grep(
    'queue\\.(schedule|register)',
    'src',
    'src/server.ts:9:await queue.register(cleanupJob);\nsrc/server.ts:10:await queue.register(digestJob);\nsrc/jobs/digest.ts:22:  await queue.schedule("digest", { account }, DAY);'
  ),
  Read('src/jobs/queue.ts'),
  Read('docs/webhooks.md', after('docs/webhooks.md')),
  Read('migrations/0041_webhook_secrets.sql'),
  Grep(
    'describe\\(',
    'test/webhooks',
    'test/webhooks/retry.test.ts:8:describe("failed deliveries", () => {\ntest/webhooks/sign.test.ts:5:describe("sign", () => {'
  ),
  Read('test/webhooks/retry.test.ts'),
  Read('test/webhooks/sign.test.ts'),
  Read('package.json'),
  Read('README.md', after('README.md'))
]
export const DID = [
  Write('migrations/0042_delivery_attempts.sql', MIGRATION),
  Write(
    'src/webhooks/retry.ts',
    after('src/webhooks/retry.ts').replace('attempt >= MAX', 'attempt > MAX')
  ),
  Edit('src/webhooks/deliver.ts', SOURCES['src/webhooks/deliver.ts']!.slice(1).split('\n')),
  Edit(
    'test/webhooks/retry.test.ts',
    [
      ' describe("failed deliveries", () => {',
      '-  it("logs and drops the event", async () => {',
      '-    await deliver(event, failing);',
      '-    expect(logger.warn).toHaveBeenCalledOnce();',
      '+  it("stops after five attempts", async () => {',
      '+    await deliverUntilDone(event, failing);',
      '+    expect(await attemptsFor(event)).toHaveLength(5);',
      '   });'
    ],
    8,
    { added: 12, removed: 17 }
  ),
  Bash(
    'pnpm migrate:dev',
    'Apply the new migration',
    '\n> harbor-api@1.8.0 migrate:dev /work\n> tsx src/db/migrate.ts\n\nApplying 0042_delivery_attempts.sql\nDone in 0.4s. The database is at 0042.',
    { time: 1.8, allowed: true }
  ),
  Bash('pnpm test webhooks', 'Run the webhook tests', run(true), { time: 4.1, exit: 1 }),
  Edit(
    'src/webhooks/retry.ts',
    [
      ' export function shouldRetry(status: number, attempt: number) {',
      '-  if (attempt > MAX_ATTEMPTS) return false;',
      '+  if (attempt >= MAX_ATTEMPTS) return false;',
      '   return status >= 500 || RETRIABLE_4XX.has(status);',
      ' }'
    ],
    16
  ),
  Bash('pnpm test webhooks', 'Run the webhook tests again', run(false), { time: 3.9 }),
  Bash(
    CHECK_DELAYS,
    'Try it against an endpoint that always fails',
    ['30s', '120s', '600s', '3600s', 'none']
      .map((d, i) => `attempt ${i + 1} status 503 next in ${d}`)
      .join('\n') + '\nrows recorded: 5',
    { time: 2.2 }
  )
]
const NEW_TESTS = [
  '   });',
  '+',
  '+  it.each(REPLAYS)("%s", async (_, args, sent) => {',
  '+    await replayFailed(args);',
  '+    expect(await scheduled()).toHaveLength(sent);',
  '+  });',
  ' });'
]

export const ADDED = [
  Read('package.json'),
  Read('src/jobs/queue.ts'),
  Edit('test/webhooks/retry.test.ts', NEW_TESTS, 12),
  Write('src/cli/replay-failed.ts', REPLAY),
  Bash('pnpm test webhooks', 'Run the webhook tests', run(false, 3), { time: 4 })
]

export const ROUTES = [
  'accounts',
  'api-keys',
  'audit',
  'billing',
  'endpoints',
  'events',
  'exports',
  'invites',
  'invoices',
  'limits',
  'login',
  'members',
  'payments',
  'plans',
  'refunds',
  'reports',
  'sessions',
  'teams'
]
const one = (r: string) => r.replace(/s$/, '').replace('-', ' '),
  Cap = (t: string) => t.charAt(0).toUpperCase() + t.slice(1)
const route = (r: string) => `import { Hono } from "hono";
import { db } from "../db";

export const routes = new Hono();

routes.get("/:id", async (c) => {
  const found = await db.find("${r}", c.req.param("id"));
  if (!found) return c.json({ message: "Not found" }, 404);
  return c.json(found);
});`
const places = ROUTES.map(
  (r) => `src/routes/${r}.ts:8:  if (!found) return c.json({ message: "Not found" }, 404);`
)
const inside = [
  Grep('c\\.json\\(\\{ message', 'src', places.join('\n')),
  ...ROUTES.slice(0, 9).map((r) => Read(`src/routes/${r}.ts`, route(r))),
  Grep('message:', 'docs/errors.md', 'docs/errors.md:14:{ "message": "Not found" }')
]
const agent = Agent(
  {
    description: 'Find every error response',
    prompt:
      'Find every place in src/ that builds an error response by hand. For each one give the file, the line and the status code. Do not change anything.',
    subagent_type: 'Explore'
  },
  {
    calls: inside,
    time: 48,
    out: `There are ${ROUTES.length} places, one in each file in src/routes. All of them are 404s on line 8, with the same body. docs/errors.md describes the old format on line 14.`
  }
)
const edits = ROUTES.flatMap((r, i) => [
  ...(i > 8 ? [Read(`src/routes/${r}.ts`, route(r))] : []),
  Edit(
    `src/routes/${r}.ts`,
    [
      `   const found = await db.find("${r}", c.req.param("id"));`,
      '-  if (!found) return c.json({ message: "Not found" }, 404);',
      `+  if (!found) return problem(c, 404, "${Cap(one(r))} not found");`,
      '   return c.json(found);'
    ],
    7
  )
])
const types = Bash(
  'pnpm tsc --noEmit',
  'Check the types',
  ROUTES.slice(0, 2)
    .map((r) => `src/routes/${r}.ts(8,22): error TS2304: Cannot find name 'problem'.`)
    .join('\n') +
    `\n\nFound ${ROUTES.length} errors in ${ROUTES.length} files. The first 2 are shown.`,
  { time: 9.4, exit: 2 }
)
const script = Bash(
  ADD_IMPORT,
  'Import the helper in every route',
  ROUTES.map((r) => `src/routes/${r}.ts: import added, 0 replaced`).join('\n') +
    `\n\n${ROUTES.length} files changed, 0 skipped`,
  { time: 0.3 }
)
const again = Bash('pnpm tsc --noEmit', 'Check the types again', '', { time: 9.1 })
const left = Bash(FIND_OLD, 'Look for the old format anywhere else', '', { time: 0.1 })
const test = Bash('pnpm test', 'Run every test', undefined, { ago: 21 })

export const FOUND = [agent]
export const MOVED = [
  Write(
    'src/problem.ts',
    'import type { Context } from "hono";\n\n// Every error leaves the API in this shape.\nexport const problem = (c: Context, status: 400 | 404 | 409, title: string) =>\n  c.json({ type: "about:blank", title, status }, status);'
  ),
  ...edits,
  types,
  script,
  again,
  left,
  test
]
