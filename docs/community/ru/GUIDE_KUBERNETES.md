# Установка nxs-anomaly через Helm

## Перед началом

Подготовьте доступ kubectl к кластеру, Helm, чарт вашей редакции, namespace и PostgreSQL. Создайте Secret окружения в namespace с `NXS_ANOMALY_DB_DSN` и учётными данными приложения. [Способы установки](INSTALLATION.md). [Установка Helm](https://helm.sh/docs/intro/install/).

## Подключение и настройка

Выполните команды из корня репозитория. Задайте имя релиза в `RELEASE` и существующий namespace в `NS`. Добавьте блок в `values.yaml`, подставив имя Secret приложения. Выберите один источник секретов.

```yaml
existingSecret:
  enabled: true
  name: nxs-anomaly
```

Проверьте манифесты, затем выполните установку и тесты. Для доступа к интерфейсу настройте [Ingress](GUIDE_INGRESS.md) или используйте `kubectl port-forward`.

```bash
helm template "$RELEASE" deploy/helm/nxs-anomaly -n "$NS" -f values.yaml
helm upgrade --install "$RELEASE" deploy/helm/nxs-anomaly -n "$NS" -f values.yaml --wait
helm test "$RELEASE" -n "$NS"
```

## Проверка и устранение неполадок

Проверьте readiness подов, /health и доставку одного тестового алерта через воркер. При ошибках планирования или монтирования откройте kubectl describe pod, при ошибках миграций и доступа — журналы API и воркера. Храните values в системе контроля версий.

[Справочник по развёртыванию](DEPLOY.md) · [Каталог интеграций](INTEGRATIONS.md)
