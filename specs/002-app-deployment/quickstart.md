# Запуск и проверка приложения

Команды выполняются из корня репозитория. Для локального запуска нужны Make и Docker с Compose v2. Для запуска API на хосте нужен Go из `go.mod`.

## Local run

```sh
make run
curl -fsS http://localhost:8080/api/1/auth/csrf-token
make status
```

API возвращает HTTP 200 и токен. В списке Compose база и API имеют статус healthy, а контейнер миграций завершается с кодом 0. `make logs` показывает логи контейнеров, включая тестовые письма API.

`make stop` останавливает контейнеры и сохраняет данные. После повторного `make run` они снова доступны.

## Local debug

`make debug` останавливает контейнер API, если он запущен, и ждёт готовности PostgreSQL. Первая подготовка схемы и запуск API на хосте выполняются командами Go.

```sh
make debug
export DATABASE_URL='postgres://tutor:tutor_local@127.0.0.1:55432/tutor?sslmode=disable'
export APP_ORIGIN='http://localhost:8080'
export HTTP_ADDR='127.0.0.1:8080'
export GOAUTH_SECRET='tutor-local-only-secret-change-outside-compose'
go tool goauth migrate --driver postgres --dsn "$DATABASE_URL"
go run ./cmd/tutor-api migrate
go run ./cmd/tutor-api serve
```

В Compose работает только PostgreSQL. Проверьте API с хоста:

```sh
curl -fsS http://localhost:8080/api/1/auth/csrf-token
```

В отладчике задайте те же переменные и команду `serve` для пакета `./cmd/tutor-api`.

Завершите процесс API на хосте перед `make run`. Чтобы остановить оба компонента после отладки, сначала завершите процесс API, затем вызовите `make stop` для PostgreSQL.

Можно задать `LOCAL_HTTP_PORT` и `LOCAL_POSTGRES_PORT` перед запуском Compose. Подставьте выбранные порты в адрес базы, origin и адрес, который слушает API на хосте.

Если меняли пароль PostgreSQL, укажите его в DSN или используйте DSN без пароля и задайте `PGPASSWORD`.

## Staging

В репозитории GitHub создайте environment `staging` и разрешите деплой из `main`. Runner должен подключаться к Docker Engine по SSH. На машине нужны Docker CLI, доступ SSH-пользователя к сокету Docker и доступ сборки к Docker Hub и Go module proxy.

До первого деплоя подготовьте два внешних тома на целевом Docker Engine. `tutor-staging-postgres` хранит данные PostgreSQL. `tutor-staging-backups` хранит дампы и должен допускать запись внутри контейнера от UID 0. Для проверки на отдельном Docker Engine создайте обычные именованные тома:

```sh
docker volume create tutor-staging-postgres
docker volume create tutor-staging-backups
```

Если PostgreSQL уже развёрнут по прежней схеме томов, скрипт завершится до остановки API. Перенос в новые тома выполните отдельно через проверенный дамп. Перед первым деплоем с новой конфигурацией убедитесь, что база использует оба внешних тома.

Подключите Caddy и staging API к общей Docker-сети на одном Docker Engine. Можно использовать существующую сеть Caddy. Для отдельной сети выполните на сервере:

```sh
docker network create tutor-staging-proxy
docker network connect tutor-staging-proxy ИМЯ_КОНТЕЙНЕРА_CADDY
```

Если Caddy управляется Compose, добавьте эту сеть к его существующим сетям в файле Compose и объявите её внешней (`external: true`). Тогда Caddy присоединится к ней и после пересоздания контейнера.

В блоке staging-домена в Caddyfile добавьте:

```caddyfile
reverse_proxy /api/1/* tutor-staging-api:8080
```

Директива передаёт путь `/api/1/` целиком. TLS завершается в Caddy. Порт API доступен внутри Docker-сети. Compose публикует API на loopback только для локального запуска.

| Имя | Где задать | Значение |
| --- | --- | --- |
| `SSH_HOST` | Variable | Имя SSH-хоста или IP. |
| `SSH_USER` | Variable | SSH-пользователь с доступом к Docker. |
| `SSH_PORT` | Variable | Порт SSH, по умолчанию 22. |
| `APP_ORIGIN` | Variable | Публичный HTTPS origin приложения без завершающего слэша. |
| `PROXY_NETWORK` | Variable | Имя общей сети с Caddy. По умолчанию `tutor-staging-proxy`. |
| `SSH_KEY` | Secret | Приватный ключ для автоматического входа. |
| `SSH_KNOWN_HOSTS` | Secret | Проверенная запись `known_hosts` для хоста и порта. |
| `POSTGRES_PASSWORD` | Secret | Постоянный пароль PostgreSQL. Сгенерируйте `openssl rand -hex 32`. |
| `GOAUTH_SECRET` | Secret | Постоянный секрет сессий. Сгенерируйте отдельным `openssl rand -hex 32`. |
| `MAIL_FROM` | Variable | Адрес отправителя. |
| `SMTP_HOST` | Variable | Имя SMTP-сервера без схемы и порта. Приложение использует TLS на порту 465. |
| `SMTP_USERNAME` | Secret | Имя пользователя SMTP. |
| `SMTP_PASSWORD` | Secret | Пароль SMTP. |

После сборки и до остановки API команда `tutor-api check-config` проверяет конфигурацию без отправки писем.

После мержа workflow Backend запускает тесты и проверку Compose. Деплой начнётся, если проверенный SHA всё ещё последний в `main`. Workflow передаёт этот SHA как `TUTOR_REVISION`. Скрипт собирает образ для этого коммита, сохраняет дамп и применяет миграции. Запуск завершается успешно после проверки API в контейнере и HTTP 200 по публичному HTTPS.

Для внешней проверки задайте `APP_ORIGIN` равным публичному HTTPS origin. Ожидаемый код ответа — `200`.

```sh
curl --silent --show-error --output /dev/null --write-out '%{http_code}\n' \
  --max-time 10 "$APP_ORIGIN/api/1/auth/csrf-token"
```

Сохраните пароль БД и секрет сессий между деплоями. Смена секрета сессий завершает текущие сессии. Пароль существующей базы меняется отдельной операцией в PostgreSQL.

## Дамп и восстановление staging

Каждый деплой перед миграциями сохраняет дамп в `/backups` контейнера PostgreSQL. Имя файла содержит SHA разворачиваемого коммита и время создания в UTC. Готовый файл получает суффикс `.dump` после проверки списка объектов. Дамп хранится в серверном томе.

При ошибке дампа скрипт запускает прежний API, если он работал. При ошибке миграции API остаётся остановленным. Если новый контейнер не проходит внутреннюю проверку готовности, скрипт останавливает его. Ошибка внешнего HTTPS-запроса завершает workflow с ошибкой и оставляет контейнер доступным для диагностики.

Восстановление рабочей базы выполняет оператор. Сначала проверьте дамп в отдельной пустой базе. Подставьте имя файла вместо `ИМЯ_ФАЙЛА.dump` и выполните на целевом Docker Engine:

```sh
db_container=$(docker ps -q --filter label=com.docker.compose.project=tutor-staging \
  --filter label=com.docker.compose.service=db)
docker exec --user 0 "$db_container" ls -l /backups
restore_db="tutor_restore_$(date -u +%s)_$$"
docker exec --user 0 "$db_container" sh -ec '
  createdb --username="$POSTGRES_USER" --template=template0 "$2"
  pg_restore --exit-on-error --username="$POSTGRES_USER" --dbname="$2" "$1"
' -- /backups/ИМЯ_ФАЙЛА.dump "$restore_db" && printf '%s\n' "$restore_db"
```

## Первый запуск регистрации

На новой базе создайте администратора и роль `tutor-account` перед проверкой регистрации. В local run задайте контейнер и режим go-auth так:

```bash
TUTOR_CONTAINER=$(docker compose ps -q api)
TUTOR_AUTH_ENV=dev
```

Для staging выполните на машине с Docker Engine:

```bash
TUTOR_CONTAINER=$(docker ps -q --filter label=com.docker.compose.project=tutor-staging \
  --filter label=com.docker.compose.service=api)
TUTOR_AUTH_ENV=prod
```

В Bash введите email и пароль тестового администратора. Терминал скрывает ввод пароля.

```bash
read -r -p 'Admin email: ' ADMIN_EMAIL
read -r -s -p 'Admin password: ' ADMIN_PASSWORD
printf '\n'
export ADMIN_EMAIL ADMIN_PASSWORD
docker exec -e ADMIN_EMAIL -e ADMIN_PASSWORD "$TUTOR_CONTAINER" sh -ec \
  'exec goauth seed-admin --driver postgres --dsn "$DATABASE_URL" --env "$1" --non-interactive --skip-mailer-check --app-permissions' \
  -- "$TUTOR_AUTH_ENV"
docker exec -it -e ADMIN_EMAIL -e ADMIN_PASSWORD "$TUTOR_CONTAINER" tutor-api setup-role
unset ADMIN_EMAIL ADMIN_PASSWORD
```

На staging введите код из почты администратора. Письма регистрации и приглашений приходят на адреса пользователей. Локально `setup-role` печатает письмо в терминале, а остальные письма появляются в журнале API. [Проверка регистрации и входа](../001-user-auth/quickstart.md#преподаватель-и-ученик)

## Проверка перезапуска и ошибки миграции

Для проверки сохранности данных запустите `make run`, создайте тестовую таблицу в PostgreSQL и выполните `make stop`. После повторного запуска строка должна остаться в таблице.

Для проверки ошибки миграции используйте отдельное тестовое окружение. Добавьте последним аргументом `-f` файл проверки, а перед ним укажите `-f compose.yaml -f compose.override.yaml`. В тестовом файле переопределите команду миграций:

```yaml
services:
  migrate:
    command: ['exit 42']
```

Проверьте, что `up --build --wait` завершается ошибкой, миграция возвращает код 42 и контейнер API не переходит в состояние running.
