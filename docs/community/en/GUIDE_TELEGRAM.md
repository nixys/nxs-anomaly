# Telegram bot notifications

## Before you begin

Create a bot with BotFather. Have the test recipient start the bot, obtain their numeric Telegram ID and set `NXS_ANOMALY_TELEGRAM_BOT_TOKEN` in the application secret. For a shared chat add the bot and record the chat ID. [Installation options](INSTALLATION.md). [BotFather and bot setup](https://core.telegram.org/bots/features#creating-a-new-bot).

## Connect and configure

1. Set `telegram_id` on the user and enable telegram in notification_targets.
2. In the default `webhook` mode, set `NXS_ANOMALY_TELEGRAM_WEBHOOK_SECRET` and register the public HTTPS callback with setWebhook using that secret.
   For outbound MTProto through MTProxy, select `telegramInbound.mode: mtproto`. See `deploy/telegram-mtproto/README.md` for setup, existing-card acceptance and rollback.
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
3. Agree on a cutover window. Record the webhook settings and its secret source, check `pending_update_count` and agree on how to handle pending actions. Stop automatic webhook registration. Call `deleteWebhook` with `drop_pending_updates=false`, then enable `telegramInbound.mode: mtproto`. Reconcile the Bot API queue separately.
4. When the adapter is ready, press **Ack** on an existing card and on a new card for a different alert. For each, verify the callback answer, the edit to the original message, the group state and the recorded actor. Restart the adapter and repeat, including delivery of a new card. For a stalled button, trace the event ID through receipt, the API decision and the message edit.
5. To roll back, stop the adapter, wait for the pod to exit, return the API to `webhook` mode and restore the original `setWebhook` settings, including `secret_token` and `allowed_updates`. Check the queue, notification delivery and a real button press.

[Configuration and setWebhook commands](CONFIGURATION.md#adding-a-telegram-bot) · [Integration catalogue](INTEGRATIONS.md)
