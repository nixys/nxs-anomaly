# Универсальный HTTP-приёмник задач

## Перед началом

Подготовьте HTTPS-обработчик или адаптер, который принимает POST с полями subject и body и создаёт задачу в вашем трекере. При необходимости настройте bearer-авторизацию. [Способы установки](INSTALLATION.md).

## Подключение и настройка

1. Добавьте шаг CREATE_ISSUE с `tracker_type` generic и точным URL создания задачи.
2. Сохраните сам bearer-токен в переменной, указанной через token_env.
3. Назначьте тестовую цепочку интеграции.

```json
{"kind":"CREATE_ISSUE","tracker_type":"generic","url":"https://tickets.example.org/intake","token_env":"TRACKER_API_TOKEN"}
```

## Проверка и устранение неполадок

Вызовите шаг и проверьте ответ адаптера и созданную задачу. Код 2xx означает приём запроса. При 400 проверьте преобразование полей в схему трекера. Перед ручным повтором после таймаута поищите уже созданную задачу.

[Настройка цепочек и доставки](CONFIGURATION.md) · [Каталог интеграций](INTEGRATIONS.md)

[Диагностика и ручные задачи Redmine](GUIDE_DIAGNOSTICS.md) · `technical_service.runbook_url_template` · `technical_service.redmine_profile`
