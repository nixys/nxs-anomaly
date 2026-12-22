# Generic JSON webhook

## Prepare the installation

You need a running nxs-anomaly API and worker, editor access, a test recipient and access to configure the sender. From the sender's network check the public HTTPS hostname and certificate. [Install nxs-anomaly](INSTALLATION.md).

## Connect the sender

1. In nxs-anomaly create an escalation chain that notifies the test user. In Integrations create a test integration of type `webhook`, assign the default chain and copy its routing key.
2. In the sender, map the alert title, lifecycle status and service labels to the JSON fields below. Use a stable `dedupe_key` for the incident and a new `nxs_event_id` for each distinct event. The example uses a test integration without a webhook_secret. For signed delivery, configure the shared secret and signature headers on both ends as described in the API reference.
3. Set API to the base URL of your installation and KEY to the routing key in the test shell. Run the request below from the network where the sender runs.

```bash
curl --fail-with-body -i -X POST "$API/integrations/v1/webhook/$KEY" \
  -H 'Content-Type: application/json' \
  --data-binary '{"title":"API latency","status":"firing","dedupe_key":"checkout-test","nxs_event_id":"checkout-test-01","labels":{"service":"checkout"}}'
```

## Verify the alert lifecycle

Resend the same event ID and check the duplicate response. To close the group, send status resolved with a new event ID and the original dedupe_key. In the group timeline confirm the default chain ran and compare the recipient's actual notification with its delivery attempt.

After confirming delivery, close the test incident with the matching recovery request.

```bash
curl --fail-with-body -X POST "$API/integrations/v1/webhook/$KEY" \
  -H 'Content-Type: application/json' \
  --data-binary '{"title":"API latency","status":"resolved","dedupe_key":"checkout-test","nxs_event_id":"checkout-test-02","labels":{"service":"checkout"}}'
```

## Retrying after failures

For a single unsigned JSON event, build the sender with `go build -o webhook-source ./cmd/webhook-source`. Set `NXS_ANOMALY_WEBHOOK_URL` to the full HTTPS integration URL. Persist the example request body in a durable queue before the first attempt and run `./webhook-source event.json`. Run the sender from the queue directory and supply a relative event path inside it. Absolute paths and escapes via `..` or symlinks are rejected. The sender leaves the file in place. Acknowledge the queued item only on exit code 0 (HTTP 202, including duplicate). After a process interruption, restart the sender for the unacknowledged item. Preserve event order within an incident.

On network errors, 408, 429 or 5xx the client retries the original body with backoff and respects Retry-After. Keep both identifiers on retry. Use a fresh `nxs_event_id` for every new event, including resolution. Deduplication relies on the event record still existing in the same integration. For signed requests apply this policy in the signing client.

For outbound webhook delivery the worker sets the reserved `Idempotency-Key` header from the notification ID, replacing any previously configured value. A retry after a crash keeps that key. A new notification in the same group gets another key. Authenticate the sender separately. Scope keys to the trusted sender and recipient. In one transaction insert the key under a unique constraint and apply the effect only if inserted. Return 2xx after commit, including for previously processed keys. For an external effect pass the key downstream or use a transactional outbox with an idempotent consumer. A receiver that ignores the key can repeat the effect.

## Operation and troubleshooting

For an unexpected group or missing delivery, compare the source payload and labels with the route preview. For 404 check the full route and active key. For 503 respect Retry-After. When rotating the routing key, update the sender immediately and run a fresh test. [Routing and notification configuration](CONFIGURATION.md) · [Source field mapping](ALERT_PROCESSING.md) · [HTTP responses](API.md).

[Integration catalogue](INTEGRATIONS.md)
