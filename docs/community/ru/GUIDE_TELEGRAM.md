# Уведомления через Telegram-бота

## Перед началом

Создайте бота через BotFather. Попросите тестового адресата запустить бота, узнайте числовой Telegram ID и запишите `NXS_ANOMALY_TELEGRAM_BOT_TOKEN` в секрет приложения. Для общей группы добавьте бота и сохраните ID чата. [Способы установки](INSTALLATION.md). [Создание бота через BotFather](https://core.telegram.org/bots/features#creating-a-new-bot).

## Подключение и настройка

1. Заполните `telegram_id` пользователя и включите telegram в notification_targets.
2. В режиме по умолчанию (`webhook`) для кнопок задайте `NXS_ANOMALY_TELEGRAM_WEBHOOK_SECRET` и зарегистрируйте публичный HTTPS-адрес через setWebhook с этим секретом.
   Для исходящего MTProto через MTProxy выберите `telegramInbound.mode: mtproto`. Настройка, проверка старых карточек и откат описаны в `deploy/telegram-mtproto/README.md`.
3. Общий чат команды привяжите как канал ChatOps Telegram.

```json
{"telegram_id":"123456789","notification_targets":["telegram"]}
```

Для проверки исходящей доставки через Bot API с правами администратора задайте в оболочке API, API_KEY и USER_ID и выполните команду.

```bash
curl --fail-with-body -X POST "$API/api/v1/users/$USER_ID/test-notification" \
  -H "X-API-Key: $API_KEY" -H 'Content-Type: application/json' \
  -d '{"channel":"telegram"}'
```

## Регистрация вебхука

Задайте в API публичный HTTPS URL установки. Для командного чата укажите числовой ID чата в обоих полях канала ChatOps — name и external_id. После смены токена повторите регистрацию webhook, проверьте `pending_update_count` и last_error_message.

```bash
curl --fail-with-body -X POST "https://api.telegram.org/bot$NXS_ANOMALY_TELEGRAM_BOT_TOKEN/setWebhook" \
  --data-urlencode "url=$API/integrations/v1/chatops/telegram" \
  --data-urlencode "secret_token=$NXS_ANOMALY_TELEGRAM_WEBHOOK_SECRET"
curl --fail-with-body "https://api.telegram.org/bot$NXS_ANOMALY_TELEGRAM_BOT_TOKEN/getWebhookInfo"
```

## Приём через MTProto

Адаптер Telethon устанавливает исходящее соединение через MTProxy с FakeTLS. Он принимает сообщения и нажатия inline-кнопок и передаёт их во внутренний API Anomaly. После проверки прав и выполнения команды адаптер отвечает на нажатие и обновляет исходную карточку. Для общей группы используйте её числовой ID со знаком. Сохраните токен того же бота и существующие привязки пользователей и каналов.

1. Проверьте конфигурацию на отдельном тестовом боте. Соберите адаптер и API из одной ревизии. В Helm задайте `image`, `existingSecret`, `proxyCIDR` и `proxyPort` внутри блока `telegramInbound`. Включите `networkPolicy.enabled`. Проверьте доступ адаптера к DNS, прокси и внутреннему API на TCP 8091.
2. Передайте токен Anomaly из секрета приложения. В отдельном Secret задайте `TELEGRAM_API_ID`, `TELEGRAM_API_HASH`, `MTPROXY_HOST`, `MTPROXY_SECRET` (FakeTLS с маркером ee) и `NXS_ANOMALY_TELEGRAM_ADAPTER_SECRET`. Используйте одну реплику с отдельной постоянной сессией Anomaly.
3. Согласуйте окно переключения. Сохраните параметры вебхука и источник его секрета, проверьте `pending_update_count` и согласуйте обработку остатка. Остановите автоматическую регистрацию вебхука. Вызовите `deleteWebhook` с `drop_pending_updates=false`, затем включите `telegramInbound.mode: mtproto`. Очередь Bot API требует отдельной сверки.
4. После готовности адаптера нажмите **Ack** на старой карточке и на новой карточке другого алерта. На каждой проверьте ответ кнопки, изменение исходного сообщения, состояние группы и автора Ack. После рестарта повторите проверку, включая отправку новой карточки. Если кнопка не отвечает, сопоставьте событие, решение API и результат редактирования по идентификатору события в логах.
5. Для отката остановите адаптер, дождитесь завершения пода, верните API в режим `webhook` и восстановите исходные параметры `setWebhook`, включая `secret_token` и `allowed_updates`. Проверьте очередь, доставку и реальное нажатие.

[Настройка и команды setWebhook](CONFIGURATION.md#добавление-telegram-бота) · [Каталог интеграций](INTEGRATIONS.md)
