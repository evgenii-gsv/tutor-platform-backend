# Tutor Platform Backend

## Локальный запуск

Для запуска из корня репозитория нужны Make и Docker с Compose v2.

| Команда | Действие |
| --- | --- |
| `make run` | Поднимает PostgreSQL, применяет миграции и ждёт запуска API на `http://localhost:8080`. |
| `make debug` | Поднимает PostgreSQL на порту 55432 и останавливает контейнер API. Запустите API на хосте или в отладчике. |
| `make stop` | Останавливает и удаляет контейнеры локального проекта. Данные PostgreSQL сохраняются. |
| `make status` | Показывает состояние контейнеров. |
| `make logs` | Показывает логи контейнеров в реальном времени. |

Перед возвратом из debug в run остановите API на хосте, чтобы освободить порт 8080. [Команды для отладки и проверки API](specs/002-app-deployment/quickstart.md#local-debug)

## Staging

GitHub Actions запускает тесты для pull request и после обновления `main`. Деплой обновляет staging, когда проверенный коммит остаётся последним в `main`. [Настройка staging](specs/002-app-deployment/quickstart.md#staging)

На staging письма приходят на адреса пользователей. Локально коды и ссылки доступны в `make logs`.
