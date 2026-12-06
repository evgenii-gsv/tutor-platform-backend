# Контракт запуска

Команды выполняются из корня репозитория.

| Сценарий | Команда | Условие успеха |
| --- | --- | --- |
| Local run | `make run` | Схема применена. Запрос к API на локальном порту возвращает HTTP 200. |
| Local debug | `make debug` | В Compose работает PostgreSQL, порт API свободен для запуска на хосте. |
| Остановка | `make stop` | Контейнеры локального проекта остановлены. Том PostgreSQL сохранён. |
| Staging | `bash deploy/staging.sh` | База готова, дамп сохранён, миграции прошли, новый контейнер API отвечает на проверочный запрос. Ошибка возвращает ненулевой код. |

Staging использует выбранный Docker Engine и требует HTTPS origin, секрет сессий, пароль PostgreSQL и полный SHA в `TUTOR_REVISION`.

Caddy обращается к `tutor-staging-api:8080` через сеть из `STAGING_PROXY_NETWORK`. [Настройки окружений](../quickstart.md#staging)
