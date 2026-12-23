// Sample diffs, as excerpts, from minke-design/prototypes/session/sidebar and git.
import type { FileChange } from '../state/types'

const change = (
  path: string,
  added: number,
  removed: number,
  from: number,
  text: string
): FileChange => ({ path, added, removed, from, lines: text.replace(/^\n/, '').split('\n') })

export const DELIVER = change(
  'src/webhooks/deliver.ts',
  58,
  21,
  24,
  `
 export async function deliver(event: WebhookEvent, endpoint: Endpoint) {
-  const response = await post(endpoint.url, sign(event, endpoint));
-  if (!response.ok) logger.warn("webhook failed", { event: event.id });
+  const started = Date.now();
+  const attempt = await nextAttempt(event.id, endpoint.id);
+  const response = await post(endpoint.url, sign(event, endpoint));
+  await recordAttempt({
+    ...attempt,
+    status: response.status,
+    duration: Date.now() - started,
+  });
+
+  if (!response.ok && shouldRetry(response.status, attempt.number)) {
+    await queue.schedule("webhook.retry", { event, endpoint }, backoff(attempt.number));
+  }
   return response;
 }`
)

export const RETRY = change(
  'src/webhooks/retry.ts',
  49,
  0,
  5,
  `
+const DELAYS = ["30s", "2m", "10m", "1h", "6h"].map(toMs);
+const RETRIABLE_4XX = new Set([408, 429]);
+
+export const MAX_ATTEMPTS = 5;
+
+export function backoff(attempt: number) {
+  return DELAYS[Math.min(attempt, DELAYS.length) - 1];
+}
+
+export function shouldRetry(status: number, attempt: number) {
+  if (attempt >= MAX_ATTEMPTS) return false;
+  return status >= 500 || RETRIABLE_4XX.has(status);
+}`
)

export const MIGRATION = change(
  'migrations/0042_delivery_attempts.sql',
  18,
  0,
  1,
  `
+create table delivery_attempts (
+  id           bigserial primary key,
+  event_id     uuid not null references webhook_events (id),
+  endpoint_id  uuid not null references endpoints (id),
+  number       smallint not null,
+  status       smallint,
+  duration_ms  integer,
+  attempted_at timestamptz not null default now()
+);`
)

export const RETRY_TEST = change(
  'test/webhooks/retry.test.ts',
  17,
  17,
  8,
  `
 describe("failed deliveries", () => {
-  it("logs and drops the event", async () => {
-    await deliver(event, failing);
-    expect(logger.warn).toHaveBeenCalledOnce();
+  it("stops after five attempts", async () => {
+    await deliverUntilDone(event, failing);
+    expect(await attemptsFor(event)).toHaveLength(5);
   });`
)

export const REPLAY = change(
  'src/cli/replay-failed.ts',
  31,
  0,
  1,
  `
+const { values } = parseArgs({
+  options: {
+    send: { type: "boolean", default: false },
+    since: { type: "string", default: "7d" },
+  },
+});
+
+const failed = await failedDeliveries({ since: values.since });
+for (const delivery of failed) {
+  console.log(delivery.id, delivery.endpoint.url);
+  if (values.send) await queue.schedule("webhook.retry", delivery);
+}`
)

export const DOCS = change(
  'docs/webhooks.md',
  12,
  1,
  14,
  `
-A delivery that fails is logged.
+## Retries
+
+A delivery that fails is sent again after 30s, 2m, 10m, 1h and 6h,
+then marked as failed. Run \`pnpm replay-failed\` to see those.`
)

/** What Claude changes when it is sent the feedback on the webhooks pull request. */
export const FIXES = [
  change(
    'src/webhooks/retry.ts',
    9,
    3,
    10,
    `
-export function backoff(attempt: number) {
-  return DELAYS[Math.min(attempt, DELAYS.length) - 1];
+export function backoff(attempt: number, retryAfter?: string | null) {
+  const asked = Number(retryAfter) * 1000;
+  return Math.max(asked || 0, DELAYS[Math.min(attempt, DELAYS.length) - 1]);
 }`
  ),
  change(
    'migrations/0042_delivery_attempts.sql',
    2,
    0,
    10,
    `
 );
+create index delivery_attempts_event_idx
+  on delivery_attempts (event_id, endpoint_id);`
  ),
  change(
    'src/cli/replay-failed.ts',
    2,
    2,
    9,
    `
 for (const delivery of failed) {
-  console.log(delivery.id, delivery.endpoint.url);
+  logger.info(delivery.id, delivery.endpoint.url);`
  )
]

const PATHS = [
  'src/index.ts',
  'src/types.ts',
  'test/index.test.ts',
  'src/config.ts',
  'README.md',
  'package.json'
]

/** Changes of a given size, without their lines. */
export function unknownChanges(files: number, added: number, removed: number): FileChange[] {
  const share = (total: number, index: number) =>
    Math.floor(total / files) + (index < total % files ? 1 : 0)
  return Array.from({ length: files }, (_, index) => ({
    path: PATHS[index] ?? `src/part-${index + 1}.ts`,
    added: share(added, index),
    removed: share(removed, index),
    from: 1,
    lines: []
  }))
}
