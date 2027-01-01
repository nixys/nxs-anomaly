# Трекеры задач

## Jira Cloud, GitLab Issues, Yandex Tracker и YouTrack

Добавьте шаг `CREATE_ISSUE` в редакторе цепочки эскалации. Введите базовый HTTPS-адрес без суффикса API, учётных данных, параметров и фрагмента. В `token_env` укажите имя переменной окружения worker, а в самой переменной сохраните секрет. Предоставьте право создания задач, задайте значения по умолчанию для дополнительных обязательных полей и разрешите адрес в политике исходящих запросов.

| Трекер и `tracker_type` | `project` | Секрет и настройки |
|---|---|---|
| [Jira Cloud](https://developer.atlassian.com/cloud/jira/platform/rest/v3/api-group-issues/#api-rest-api-3-issue-post) · `jira` | Ключ проекта | `email:api_token` для Basic. В `jira_issue_type` укажите название типа задачи, по умолчанию `Task`. |
| [GitLab Issues](https://docs.gitlab.com/api/issues/#create-an-issue) · `gitlab` | Числовой ID или путь `group/project` без URL-кодирования | Токен доступа для заголовка PRIVATE-TOKEN |
| [Yandex Tracker](https://yandex.ru/support/tracker/ru/api/issues/create-issue) · `yandex_tracker` | Ключ очереди | OAuth-токен. Заполните только одно поле, `yandex_org_id` для Яндекс 360 или `yandex_cloud_org_id` для Identity Hub. |
| [YouTrack](https://www.jetbrains.com/help/youtrack/devportal/api-howto-create-issue.html) · `youtrack` | Внутренний ID проекта, например `0-42` | Постоянный токен для Bearer |

```json
{"kind":"CREATE_ISSUE","tracker_type":"yandex_tracker","url":"https://api.tracker.yandex.net","project":"OPS","yandex_org_id":"123456","token_env":"TRACKER_OAUTH"}
```

Проверьте на отдельной очереди номер задачи в попытке доставки, заголовок и описание в трекере. При повторе шага в одном эпизоде ключ уведомления сохраняется для каждого сочетания трекера, адреса, организации и проекта. Новый эпизод позволяет создать ещё одну задачу. Yandex Tracker также получает этот ключ в поле `unique` для защиты от дублей. При HTTP 429 действует политика повторов. При потере ответа, отсутствии ID или другой ошибке HTTP проверьте наличие задачи перед ручным повтором (`issue_review_required`). Сбой процесса до сохранения ответа может привести к дублю. Сверка Redmine работает отдельно.

Если собственные HTTP-адаптеры используют эти четыре имени, до обновления смените их тип на `generic`.

## Универсальный HTTP-приёмник задач

### Перед началом

Подготовьте HTTPS-обработчик или адаптер, который принимает POST с полями subject и body и создаёт задачу в вашем трекере. При необходимости настройте bearer-авторизацию. [Способы установки](INSTALLATION.md).

### Подключение и настройка

1. Добавьте шаг CREATE_ISSUE с `tracker_type` generic и точным URL создания задачи.
2. Сохраните сам bearer-токен в переменной, указанной через token_env.
3. Назначьте тестовую цепочку интеграции.

```json
{"kind":"CREATE_ISSUE","tracker_type":"generic","url":"https://tickets.example.org/intake","token_env":"TRACKER_API_TOKEN"}
```

### Проверка и устранение неполадок

Вызовите шаг и проверьте ответ адаптера и созданную задачу. Код 2xx означает приём запроса. При 400 проверьте преобразование полей в схему трекера. Перед ручным повтором после таймаута поищите уже созданную задачу.

[Настройка цепочек и доставки](CONFIGURATION.md) · [Каталог интеграций](INTEGRATIONS.md)

[Диагностика и ручные задачи Redmine](GUIDE_DIAGNOSTICS.md) · `technical_service.runbook_url_template` · `technical_service.redmine_profile`
