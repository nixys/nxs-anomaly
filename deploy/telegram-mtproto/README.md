# Приём Telegram ChatOps через MTProxy

Go API и адаптер должны быть собраны из одной ревизии с поддержкой MTProto. В режиме `webhook` (по умолчанию) нажатия обслуживает прежний HTTP-обработчик. В режиме `mtproto` карточки по-прежнему отправляет Go worker через Bot API. Адаптер принимает команды и callback по MTProto и сам отвечает в Telegram. Для сети исходящего worker и для MTProxy нужны отдельные проверки.

## Развёртывание

GitLab CI публикует образ `ghcr.io/nixys/nxs-anomaly/nxs-anomaly-telegram-enterprise` с тегом SHA при изменении адаптера в main и с тегом версии при следующем релизе. Для самостоятельной сборки используйте команду `docker build -t "$ADAPTER_IMAGE" deploy/telegram-mtproto` и опубликуйте его в реестре стенда. Укажите неизменяемую ссылку на образ. В Secret приложения должен быть `NXS_ANOMALY_TELEGRAM_BOT_TOKEN`. Адаптер читает из него только этот ключ. Подготовьте отдельный Secret через действующий механизм управления секретами со следующими ключами.

| Ключ | Содержание |
| --- | --- |
| TELEGRAM_API_ID, TELEGRAM_API_HASH | Реквизиты приложения Telegram |
| MTPROXY_HOST, MTPROXY_SECRET | Хост прокси и FakeTLS-секрет с маркером ee в hex, base64url или ссылке t.me/proxy |
| NXS_ANOMALY_TELEGRAM_ADAPTER_SECRET | Случайный секрет для внутреннего listener Go API, отдельный от секрета вебхука |

Пример Helm values для установки с настроенным Vault Secrets Operator. Сначала добавьте запись с пятью ключами в Vault и примените блок `extraSecrets` в режиме `webhook`. Путь задаётся относительно KV mount приложения. Когда у `VaultStaticSecret` появится условие `SecretSynced=True`, переходите к переключению. Подставьте digest опубликованного образа и фактический CIDR прокси.

```yaml
networkPolicy:
  enabled: true
vaultSecretOperator:
  enabled: true
  extraSecrets:
    telegram-mtproto:
      path: apps/anomaly/telegram-mtproto
      destination:
        name: anomaly-test-telegram
telegramInbound:
  mode: mtproto
  existingSecret: anomaly-test-telegram
  image: "registry.example.org/anomaly/telegram-receiver@sha256:<digest>"
  proxyCIDR: 192.0.2.1/32
  proxyPort: 443
```

CNI должен применять NetworkPolicy. Проверьте egress на фактический IP и порт прокси, DNS и разрешение имени внутреннего Service. Порт 8091 Go API доступен адаптеру через отдельный ClusterIP. Проверьте и сторонние NetworkPolicy в namespace, их разрешения складываются. Порт 8091 зарезервирован для адаптера в режиме MTProto.

Deployment использует одну реплику, Recreate и файловую блокировку на PVC. Для установки используйте отдельный шифрованный том с поддержкой POSIX-блокировок, ограничьте доступ к тому и резервным копиям. Файлы сессии позволяют войти в бота. На томе хранятся также ожидающие события и ответы для восстановления после рестарта. PVC сохраняется при отключении режима. Запускайте только один релиз с данным токеном. При ротации секретов перезапустите API и адаптер.

## Проверка на тестовом боте

1. Разверните отдельные Anomaly и БД. Настройте отправителя с тестовым токеном, привязку числового Telegram ID оператора и тестовый общий чат. Создайте два тестовых алерта и запишите ID групп и состояния.
2. Отправьте карточку существующим Go worker до включения адаптера. Запишите ID чата и сообщения. Сообщение должно дойти через production-подобный маршрут Bot API.
3. Проведите переключение ниже. После Ready нажмите Ack реальным клиентом. Проверьте завершение индикатора, текст результата, исходный chat/message ID, Undo, статус и автора в Anomaly. Повторите на новой карточке другого алерта. Проверьте Undo, /alerts, навигацию и открытие карточки.
4. Повторите в личном и привязанном общем чате. Проверьте отказ в непривязанном общем чате и для пользователя без права Ack. Для отказов сверьте исходное состояние группы. Повтор доставки одного query ID должен оставить одно изменение. Новое нажатие имеет собственный query ID.
5. Перезапустите Deployment. Убедитесь, что предыдущий процесс завершился, PVC тот же, новый адаптер готов, новая карточка доставлена и нажатие обработано. Для production повторите приёмку из сети оператора, где наблюдался тайм-аут, на старой и новой карточках.

В журнале адаптера ищите ключ bot/callback/query или bot/message/chat/message. Сопоставьте event_received, telegram_command_decision и telegram_command_result в API, callback_answered и message_delivered. После истечения callback команда может уже быть применена, а редактирование ещё может пройти. Если текст исходной карточки недоступен, адаптер может заменить только клавиатуру. Если сообщение удалено, сверяйте результат в Anomaly. После аварии в момент ответа всплывающий текст может потеряться. Ключ в PostgreSQL сохраняется в транзакции команды, а очередь на PVC позволяет продолжить доставку результата. При восстановлении БД и PVC из резервных копий согласуйте их точки восстановления.

## Переключение и откат

1. Согласуйте окно и тестовые группы с владельцем. Предварительно установите совместимые API, worker и chart в режиме webhook. Подготовьте обе версии values, источник секрета вебхука, исходный сертификат при его использовании и источник явно заданного ip_address. Поле ip_address из getWebhookInfo может быть результатом DNS.
2. Непосредственно перед окном сохраните getWebhookInfo в закрытое хранилище. Зафиксируйте URL, max_connections, allowed_updates, has_custom_certificate, pending_update_count, время и последнюю ошибку. Уточните исходные параметры setWebhook у владельца. secret_token Telegram обратно не выдаёт. Приостановите внешнюю автоматизацию регистрации и согласуйте обработку остатка очереди.
3. При ненулевой очереди предпочтительно дождаться подтверждённой обработки старым получателем. Если доставка по вебхуку всё ещё невозможна, согласуйте с владельцем ручной повтор конкретных операций со сверкой состояния. Не включайте одновременно автоматическое повторное применение остатка через Bot API и MTProto.
4. Вызовите `deleteWebhook` с `drop_pending_updates=false`. Успешный ответ содержит `"result": true`. Затем вызовите `getWebhookInfo` и проверьте `"url": ""`. Счётчик `pending_update_count` может остаться положительным. Для проверки MTProto сделайте новое нажатие после запуска адаптера; сохранённое обновление Bot API требует отдельной сверки.
   Примените режим `mtproto`. Проверьте ревизию values в Argo CD, режим `NXS_ANOMALY_TELEGRAM_INBOUND_MODE=mtproto` у API, сессионный PVC в состоянии `Bound` и одну реплику адаптера в состоянии `Ready`. В этом режиме HTTP-обработчик прежнего вебхука возвращает 404. Завершите проверку реальным нажатием **Ack** на старой и новой тестовых карточках, как описано выше.
5. Для отката сначала остановите адаптер и дождитесь завершения пода. Синхронизируйте режим webhook на всех API-репликах. Восстановите setWebhook с исходными URL, secret_token, allowed_updates, max_connections и исходными настройками сертификата/IP. Сверьте getWebhookInfo, счётчик ожидающих событий, исходящую карточку и реальный результат нажатия. Исходный тайм-аут может повториться. Публичный маршрут сохраняется для отката.

Команды для шага 4 (Bash, curl и jq). Используйте токен действующего бота из Secret приложения. Вторая команда выводит только адрес вебхука и размер очереди.

```bash
(
  set +x
  set -euo pipefail
  : "${NXS_ANOMALY_TELEGRAM_BOT_TOKEN:?}"
  telegram() {
    local method=$1
    shift
    printf 'url = "https://api.telegram.org/bot%s/%s"\n' "$NXS_ANOMALY_TELEGRAM_BOT_TOKEN" "$method" |
      curl -q --silent --show-error --fail --config - "$@"
  }
  telegram deleteWebhook --data 'drop_pending_updates=false' | jq -e '.ok and .result'
  telegram getWebhookInfo | jq -e 'select(.ok) | .result | {url, pending_update_count}'
)
```

[События Telethon](https://docs.telethon.dev/en/stable/modules/events.html) · [Подтверждение callback](https://core.telegram.org/method/messages.setBotCallbackAnswer) · [Управление вебхуком](https://core.telegram.org/bots/api#deletewebhook)
