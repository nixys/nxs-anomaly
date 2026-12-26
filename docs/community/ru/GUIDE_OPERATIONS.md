# Операции

В разделе «Операции» выберите команду. Для подмены укажите расписание, коллегу и будущий интервал до 31 дня. Весь интервал должен принадлежать вам. Получатель принимает или отклоняет запрос, инициатор может его отменить. При подтверждении система повторно проверяет смену и создаёт замену.

В алертах задайте ключ project, значение проекта и 12 часов. При пустом значении появятся до 100 групп по числу алертов. Выберите группу для детализации. Ссылка сохраняет длительность окна. При каждом запросе сервер отсчитывает её от текущего времени. Старые ссылки с from и to сохраняют фиксированные границы.

На странице статуса публикуйте только согласованные сообщения с компонентом и состоянием. Ссылку /api/status/{page} можно открыть без авторизации. RSS доступен через ?rss=1, фильтр компонента через &component=cart. Отключение страницы отзывает и ленту. Ранее скачанные сообщения остаются у читателей.

## Grafana и деплои

Добавьте в панель Grafana Data link с адресом ниже. Замените домены, команду, сервис, UID и номер панели. После входа проверьте данные и создайте черновик. Для сопоставления выберите инцидент и окружение. Кандидаты за два часа до первого события отбираются по команде, сервису и окружению. Совпадение по времени не доказывает причину.

После успешной выкладки отправьте событие из GitLab CI или [Argo CD Notifications](https://argo-cd.readthedocs.io/en/stable/operator-manual/notifications/services/webhook/). Используйте отдельный ключ с правами редактирования, храните его в защищённых переменных или Secret. Ниже приведены ссылка, команда для задания GitLab с jq и curl и поля data для argocd-notifications-cm. Подпишите приложение аннотацией notifications.argoproj.io/subscribe.on-anomaly.anomaly со значением "".

```text
https://anomaly.example/operations?team_id=team_1&service=cart&title=Cart&dashboard=https%3A%2F%2Fgrafana.example%2Fd%2Fuid%2Fcart%3FviewPanel%3D7%26from%3D${__from}%26to%3D${__to}
```

```sh
jq -n --arg id "$CI_PROJECT_ID-$CI_JOB_ID" --arg version "$CI_COMMIT_SHA" --arg env "$CI_ENVIRONMENT_NAME" '{team_id:"team_1",kind:"deploy",action:"create",source:"gitlab",service:"cart",event_id:$id,version:$version,environment:$env}' |
  curl -fsS -H "X-API-Key: $ANOMALY_KEY" -H 'Content-Type: application/json' --data-binary @- https://anomaly.example/api/v1/operations
```

```yaml
service.webhook.anomaly: |
  url: https://anomaly.example/api/v1/operations
  headers:
  - name: Content-Type
    value: application/json
  - name: X-API-Key
    value: $anomaly-key
trigger.on-anomaly: |
  - when: app.status.operationState.phase == 'Succeeded'
    oncePer: app.status.operationState.finishedAt
    send: [deployment]
template.deployment: |
  webhook:
    anomaly:
      method: POST
      body: |
        {"team_id":"team_1","kind":"deploy","action":"create","source":"argocd","service":"cart","environment":"production","event_id":"{{.app.metadata.name}}-{{.app.status.operationState.finishedAt}}","at":"{{.app.status.operationState.finishedAt}}","version":"{{.app.status.sync.revision}}"}
```

## Подписка на страницу статуса

Настройте SMTP на API и worker (включая `NXS_ANOMALY_SMTP_HOST` и адрес отправителя), используйте HTTPS. Откройте страницу, запросите код и введите адрес и код из письма. Код действует 10 минут, новый запрос разрешён через минуту. Вход действует сутки и заменяет предыдущий сеанс на этой странице.

Укажите точное имя компонента с учётом регистра или оставьте поле пустым для всех обновлений. Нажмите «Подписаться / обновить». Действует один фильтр на адрес и страницу. Письма приходят только по новым публикациям. Для отмены нажмите «Отписаться». Выход сохраняет подписку. При ошибке SMTP worker делает до пяти попыток. Письмо, уже переданное почтовому серверу, отозвать нельзя.
