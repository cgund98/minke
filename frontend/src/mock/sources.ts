// Sample files of harbor-api, from minke-design/prototypes/session/file-viewer. A line starts with
// '+' or '-' where the session changed it, and with a space otherwise.
export const SOURCES: Record<string, string> = {
  'src/webhooks/deliver.ts': String.raw`
 // Sends events to the endpoints that customers registered.
 import { randomUUID } from "node:crypto";
 import { db } from "../db";
-import { logger } from "../logger";
+import { queue } from "../jobs/queue";
+import { backoff, shouldRetry } from "./retry";
 import { sign } from "./sign";
 import type { Endpoint, WebhookEvent } from "./types";
 
-const TIMEOUT = 30_000;
+const TIMEOUT_MS = 10_000;
 const HEADERS = {
   "Content-Type": "application/json",
   Accept: "application/json",
   "User-Agent": "Harbor-Webhooks/1",
 };
 
 // What the endpoint answered. Its body is never read.
 type Answer = {
   ok: boolean;
   status: number;
 };
 
-// Sends one event to one endpoint.
-// A failure is logged, and the event is dropped.
-// Callers should not wait for the answer.
+// Sends one event to one endpoint and records the attempt.
+// A failure is scheduled again until shouldRetry says to stop.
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
 }
 
 // Every endpoint that subscribed to this type of event gets its own delivery.
 export async function deliverAll(event: WebhookEvent) {
   const endpoints = await db.endpoints.subscribedTo(event.type);
-  for (const endpoint of endpoints) {
-    try {
-      await deliver(event, endpoint);
-    } catch (error) {
-      logger.warn("webhook failed", { event: event.id, error });
-    }
-  }
+  // One slow endpoint must not hold up the others.
+  await Promise.all(endpoints.map((endpoint) => deliver(event, endpoint)));
 }
 
+type Attempt = {
+  id: string;
+  eventId: string;
+  endpointId: string;
+  number: number;
+};
+
+// Attempts are numbered from 1, and counted for each event and endpoint.
+// Two never run at once for the same pair, so the last number can be read
+// without a lock.
+async function nextAttempt(eventId: string, endpointId: string): Promise<Attempt> {
+  const last = await db.deliveryAttempts.latest(eventId, endpointId);
+  return { id: randomUUID(), eventId, endpointId, number: (last?.number ?? 0) + 1 };
+}
+
+// A status of 0 means that nothing answered. It is stored as null, so that
+// averages over real answers stay right.
+async function recordAttempt(attempt: Attempt & { status: number; duration: number }) {
+  await db.deliveryAttempts.insert({
+    event_id: attempt.eventId,
+    endpoint_id: attempt.endpointId,
+    number: attempt.number,
+    status: attempt.status || null,
+    duration_ms: attempt.duration,
+  });
+}
+
 async function post(url: string, signed: { body: string; signature: string }): Promise<Answer> {
-  const response = await fetch(url, {
-    method: "POST",
-    headers: { ...HEADERS, "Harbor-Signature": signed.signature },
-    body: signed.body,
-    signal: AbortSignal.timeout(TIMEOUT),
-  });
-  return response;
+  try {
+    return await fetch(url, {
+      method: "POST",
+      headers: { ...HEADERS, "Harbor-Signature": signed.signature },
+      body: signed.body,
+      signal: AbortSignal.timeout(TIMEOUT_MS),
+    });
+  } catch {
+    // Refused, timed out or cut off.
+    // No answer at all counts as a failure that can be retried.
+    return { ok: false, status: 0 };
+  }
 }`,
  'src/webhooks/retry.ts': String.raw`
+import { db } from "../db";
+import { deliver } from "./deliver";
+import type { Endpoint, WebhookEvent } from "./types";
+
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
+}
+
+// Runs when a scheduled retry is due. The endpoint may have changed since the
+// first attempt, so it is read again instead of trusting the job.
+export async function runRetry({ event, endpoint }: RetryJob) {
+  const current = await db.endpoints.find(endpoint.id);
+  if (!current || current.disabled) return;
+  await deliver(event, current);
+}
+
+// The queue calls this by name.
+export const retryJob = { name: "webhook.retry", run: runRetry };
+
+// Deliveries that used up every attempt, newest first.
+export async function failedDeliveries({ since }: { since: string }) {
+  return db.deliveryAttempts.findMany({
+    where: {
+      number: MAX_ATTEMPTS,
+      attempted_at: { gte: new Date(Date.now() - toMs(since)) },
+    },
+    orderBy: { attempted_at: "desc" },
+  });
+}
+
+type RetryJob = { event: WebhookEvent; endpoint: Endpoint };
+
+// "30s", "2m", "1h" or "7d" in milliseconds.
+function toMs(text: string) {
+  const units = { s: 1_000, m: 60_000, h: 3_600_000, d: 86_400_000 };
+  const [, amount, unit] = text.match(/^(\d+)([smhd])$/) ?? [];
+  if (!unit) throw new Error("Not a duration: " + text);
+  return Number(amount) * units[unit as keyof typeof units];
+}`,
  'src/webhooks/sign.ts': String.raw`
 import { createHmac } from "node:crypto";
 import type { Endpoint, WebhookEvent } from "./types";
 
 // The signature covers the exact bytes that are sent, so sign and send the same string.
 export function sign(event: WebhookEvent, endpoint: Endpoint) {
   const body = JSON.stringify(event);
   const signature = createHmac("sha256", endpoint.secret).update(body).digest("hex");
   return { body, signature };
 }`,
  'docs/webhooks.md': String.raw`
 # Webhooks
 
 Harbor signs each event and posts it to every endpoint that subscribed to it. This page is for people who work on **harbor-api**; the guide for customers lives in the docs site.
 
 ## Sending an event
 
 Call ${'`'}deliverAll${'`'} with the event. It finds the subscribed endpoints and sends the event to each one. The code is in [deliver.ts](../src/webhooks/deliver.ts).
 
 ${'```'}ts
 await deliverAll({
   id: "evt_01HF",
   type: "invoice.paid",
   data: { invoice: "inv_204" },
 });
 ${'```'}
 
 ## Signature
 
 The ${'`'}Harbor-Signature${'`'} header holds an HMAC of the body, made with the endpoint's secret. A receiver should:
 
 1. Read the body as raw bytes, before parsing it.
 2. Compute the HMAC with its own copy of the secret.
 3. Compare the two in constant time.
 
 See [sign.ts](../src/webhooks/sign.ts) for our side of it.
 
 ## When a delivery fails
 
 ${'```'}mermaid
 flowchart LR
   event[Event] --> sign[Sign the body]
   sign --> post[Post to the endpoint]
   post -->|2xx| done[Delivered]
   post -->|other, or 30 s| drop[Logged and dropped]
 ${'```'}
 
 A delivery fails when the endpoint answers with anything other than a 2xx status, or does not answer in 30 seconds.
 
 > Failed deliveries are logged and dropped. They are not sent again.
 
 ## Event types
 
 | Type | Sent when | Payload |
 | --- | --- | --- |
 | ${'`'}invoice.paid${'`'} | A payment for the whole invoice settles | ${'`'}invoice${'`'} |
 | ${'`'}invoice.overdue${'`'} | The due date passes without payment | ${'`'}invoice${'`'} |
 | ${'`'}account.closed${'`'} | The owner closes the account | ${'`'}account${'`'} |
 
 ## Testing on your own machine
 
 - Start the API with ${'`'}pnpm dev${'`'}.
 - Create an endpoint that points at a local server.
 - Run the tests with ${'`'}pnpm test webhooks${'`'}.
 
 ### Rotating a secret
 
 An endpoint can hold two secrets while its owner moves from one to the other. Both are stored by the migration in [0041_webhook_secrets.sql](../migrations/0041_webhook_secrets.sql).`,
  'README.md': String.raw`
 # harbor-api
 
 The API behind Harbor: accounts, endpoints and webhook delivery.
 
 ## Run it
 
 ${'```'}sh
 pnpm install
 pnpm dev
 ${'```'}
 
 The server listens on port 3000. Webhooks are described in [docs/webhooks.md](docs/webhooks.md).`
}
