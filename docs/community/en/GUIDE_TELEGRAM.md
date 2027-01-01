# Telegram bot notifications

For outbound delivery through a TLS relay, see [GOST on Kubernetes](PROXY.md#telegram-via-the-bundled-gost-proxy-on-kubernetes).

## Incoming Telegram traffic paths

```text
Webhook (default)
  Telegram ── HTTPS POST ──► public ingress ──► API /integrations/v1/chatops/telegram

MTProto
  Telethon adapter ── outbound FakeTLS ──► MTProxy ──► Telegram
  Telegram updates ── over the established connection ──► adapter
  adapter ── internal ClusterIP :8091 ──► API
```

In MTProto mode the adapter receives commands and button presses on the connection it opened. It also acknowledges callbacks over that connection. Alert notifications still leave the worker through the Bot API. [Outbound traffic diagrams](PROXY.md#outbound-telegram-traffic-paths).

## Before you begin

Create a bot with BotFather. Have the test recipient start the bot, obtain their numeric Telegram ID and set `NXS_ANOMALY_TELEGRAM_BOT_TOKEN` in the application secret. For a shared chat add the bot and record the chat ID. [Installation options](INSTALLATION.md). [BotFather and bot setup](https://core.telegram.org/bots/features#creating-a-new-bot).

## Connect and configure

1. Set `telegram_id` on the user and enable telegram in notification_targets.
2. In the default `webhook` mode, set `NXS_ANOMALY_TELEGRAM_WEBHOOK_SECRET` and register the public HTTPS callback with setWebhook using that secret.
   To receive commands and button presses through MTProxy, use `telegramInbound.mode: mtproto`. The worker continues to send alerts through the HTTPS Bot API using the same bot and chat. If delivery uses `NXS_ANOMALY_DELIVERY_PROXY_TELEGRAM_URL`, keep its current value.
3. Link the team's shared chat as a Telegram ChatOps channel.

```json
{"telegram_id":"123456789","notification_targets":["telegram"]}
```

To check outbound Bot API delivery as an administrator, set API, API_KEY and USER_ID in your shell and run:

```bash
curl --fail-with-body -X POST "$API/api/v1/users/$USER_ID/test-notification" \
  -H "X-API-Key: $API_KEY" -H 'Content-Type: application/json' \
  -d '{"channel":"telegram"}'
```

## Webhook registration

Set API to the installation HTTPS URL. For a team chat set both name and `external_id` on its ChatOps channel to the numeric chat ID. After a token change register the webhook again and check `pending_update_count` and last_error_message.

```bash
curl --fail-with-body -X POST "https://api.telegram.org/bot$NXS_ANOMALY_TELEGRAM_BOT_TOKEN/setWebhook" \
  --data-urlencode "url=$API/integrations/v1/chatops/telegram" \
  --data-urlencode "secret_token=$NXS_ANOMALY_TELEGRAM_WEBHOOK_SECRET"
curl --fail-with-body "https://api.telegram.org/bot$NXS_ANOMALY_TELEGRAM_BOT_TOKEN/getWebhookInfo"
```

## Receive commands through MTProto

The Telethon adapter connects out through a FakeTLS MTProxy. It receives messages and inline button presses and forwards them to Anomaly’s internal API. After Anomaly authorizes and executes a command, the adapter answers the callback and updates the original card. Use the signed numeric chat ID for a shared group. Keep the same bot token and existing user and channel bindings.

1. Test with a separate bot first. Build the adapter and API from the same revision. Set `image`, `existingSecret`, `proxyCIDR` and `proxyPort` under `telegramInbound` in Helm. Enable `networkPolicy.enabled`. Verify that the adapter can reach DNS, the proxy and the internal API on TCP 8091.
2. Supply the Anomaly bot token from the application secret. In a separate Secret set `TELEGRAM_API_ID`, `TELEGRAM_API_HASH`, `MTPROXY_HOST`, `MTPROXY_SECRET` (FakeTLS with the ee marker) and `NXS_ANOMALY_TELEGRAM_ADAPTER_SECRET`. Run one replica with a dedicated persistent Anomaly session.
   If you use Vault Secrets Operator, put the five adapter keys in a separate Vault entry. Add its path under `vaultSecretOperator.extraSecrets` in Helm and use the same Kubernetes Secret name for `destination.name` and `telegramInbound.existingSecret`. After synchronization, check the `VaultStaticSecret` for `SecretSynced=True`. The adapter reads the bot token from the existing application Secret. Pin the adapter image by digest, including when a release reuses a version tag.
3. Agree on a cutover window. Record the webhook settings and its secret source, check `pending_update_count` and agree on how to handle pending actions. Stop automatic webhook registration. Call `deleteWebhook` with `drop_pending_updates=false`, then enable `telegramInbound.mode: mtproto`. Check that `getWebhookInfo` returns an empty `url`. The `pending_update_count` can still be positive. Reconcile pending actions with the group state in Anomaly: retaining the Bot API queue does not guarantee that MTProto will process those updates.
4. Check that the API has `NXS_ANOMALY_TELEGRAM_INBOUND_MODE=mtproto`, the session PVC is `Bound`, and the single adapter replica is `Ready`. Press **Ack** on an existing card and on a new card for a different alert. For each, verify the callback answer, the edit to the original message, the group state and the recorded actor. Restart the adapter and repeat, including delivery of a new card. For a stalled button, trace the event ID through receipt, the API decision and the message edit.
5. To roll back, stop the adapter, wait for the pod to exit, return the API to `webhook` mode and restore the original `setWebhook` settings, including `secret_token` and `allowed_updates`. Check the queue, notification delivery and a real button press.

[Configuration and setWebhook commands](CONFIGURATION.md#adding-a-telegram-bot) · [Integration catalogue](INTEGRATIONS.md)

## Message buttons

✅ Acknowledge · 🟢 Resolve · 🔕 Silence 1h / 4h / 8h · 🔗 Open in nxs-anomaly

After acknowledgement use ↩️ Undo acknowledge. After resolution use 🔄 Reopen. The group link requires a public URL.

📋 Create issue · 🔍 Runbooks · 📈 Panel · 📊 Dashboard

In /alerts, **Acknowledge all open** and **Silence all 1h** first show how many groups you can act on across all pages. Tap **Confirm** within two minutes. If the set of groups, their episodes or their statuses change, open /alerts again. Typed bulk commands run immediately.

[Diagnostics and manual Redmine tickets](GUIDE_DIAGNOSTICS.md)
