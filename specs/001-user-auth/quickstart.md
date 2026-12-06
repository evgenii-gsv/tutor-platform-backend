# Проверка интеграции go-auth через API

Запускайте после реализации из корня проекта. Понадобятся Go 1.27.x с
актуальным патчем, Docker, curl, jq и openssl. Сверяемся с [контрактом](../../api/openapi.yaml)
и [этапами плана](plan.md). Коды и ссылки берём из вывода процесса.

## Проверка go-auth v0.5.6

На PostgreSQL 18.7 с Go 1.27.4 CLI go-auth v0.5.6 применил схему
до ревизии `000006`. HTTP-проверка прошла регистрацию, подтверждение,
вход, обновление cookies и выход. До подтверждения вход вернул
`step: verify_email`, а защищённая ручка — `401`. После подтверждения
ответ содержал `step: sign_in`. Пароли и токены сессий в JSON отсутствовали.
Email сравнивался без учёта регистра и крайних пробелов.

Сессия с делегированным правом выдала приглашение. Повтор и выдача на
занятый аккаунтом адрес отклонились. Ученик подтвердил аккаунт одним
письмом и вошёл отдельно. При отказе почты запись go-auth сохранилась.
После входа обоих типов аккаунтов доступен ID попытки из служебного имени.

## Запуск локального сервиса

```bash
docker run --rm -d --name tutor-goauth-pg \
  -p 127.0.0.1:55432:5432 -e POSTGRES_DB=tutor \
  -e POSTGRES_USER=tutor -e POSTGRES_PASSWORD=tutor_local postgres:18
docker exec tutor-goauth-pg pg_isready -U tutor -d tutor
```

Перейдите к миграциям после `accepting connections`.

```bash
umask 077
TUTOR_AUTH_TMP="$(mktemp -d)"
export DATABASE_URL='postgres://tutor:tutor_local@127.0.0.1:55432/tutor?sslmode=disable'
export APP_ORIGIN='http://localhost:8080'
API_BASE="$APP_ORIGIN/api/1"
export HTTP_ADDR='127.0.0.1:8080'
export GOAUTH_SECRET="$(openssl rand -hex 32)"
go tool goauth migrate --driver postgres --dsn "$DATABASE_URL"
go run ./cmd/tutor-api migrate
```

На чистой локальной базе задайте `ADMIN_EMAIL` и `ADMIN_PASSWORD` для
тестового администратора. Создайте его и настройте роль `tutor-account`
вне публичного сервиса.

```bash
go tool goauth seed-admin --driver postgres --dsn "$DATABASE_URL" \
  --env dev --non-interactive --skip-mailer-check --app-permissions
go run ./cmd/tutor-api setup-role
```

Введите код из письма, которое `setup-role` напечатает в терминале.
Команда выдаёт технической роли `goauth.app.invites.create`.
Запустите сервис. `tee` сохраняет копию stdout для проверок через jq.

```bash
go run ./cmd/tutor-api serve | tee "$TUTOR_AUTH_TMP/mail.jsonl"
```

Для запросов используйте отдельные cookie jar.

```bash
teacher_jar="$TUTOR_AUTH_TMP/teacher.cookies"
student_jar="$TUTOR_AUTH_TMP/student.cookies"

post_json() {
  local jar="$1" route="$2" csrf
  shift 2
  csrf="$(curl -fsS -b "$jar" -c "$jar" "$API_BASE/auth/csrf-token" | jq -er .token)" || return
  curl -fsS -b "$jar" -c "$jar" -X POST -H "Origin: $APP_ORIGIN" \
    -H "X-CSRF-Token: $csrf" -H 'Content-Type: application/json' "$@" "$API_BASE$route"
}
```

Функция получает CSRF заново перед каждым запросом. Cookie jar сохраняет
ротацию cookies во время входа и продления.

## Преподаватель и ученик

```bash
post_json "$teacher_jar" /auth/register \
  -d '{"email":"teacher@example.test","first_name":"Анна","last_name":"Иванова","password":"Tutor local teacher passphrase 42"}'
```

Возьмите код преподавателя из вывода сервиса и положите в переменную
`teacher_code`. Проверьте, что вход до подтверждения не открывает `GET /api/1/me`.

```bash
jq -nc --arg code "$teacher_code" '{code:$code}' |
  post_json "$teacher_jar" /auth/verify-email --data-binary @-

post_json "$teacher_jar" /auth/login \
  -d '{"email":"teacher@example.test","password":"Tutor local teacher passphrase 42"}'

teacher_id="$(curl -fsS -b "$teacher_jar" -c "$teacher_jar" "$API_BASE/me" |
  jq -er 'select(.role == "teacher") | .user_id')"

post_json "$teacher_jar" /student-invitations \
  -d '{"email":"student@example.test","first_name":"Иван","last_name":"Петров"}'
```

Возьмите токен из ссылки ученика в выводе сервиса и положите в переменную
`invite_token`. Одного письма достаточно.

```bash
jq -nc --arg token "$invite_token" '{token:$token,password:"Tutor local student passphrase 42"}' |
  post_json "$student_jar" /student-invitations/accept --data-binary @-

post_json "$student_jar" /auth/login \
  -d '{"email":"student@example.test","password":"Tutor local student passphrase 42"}'

curl -fsS -b "$student_jar" -c "$student_jar" "$API_BASE/me" |
  jq -e --arg teacher "$teacher_id" \
    '.role == "student" and .teacher_id == $teacher and .first_name == "Иван" and .last_name == "Петров"'
jq -se '[.[] | select(.recipient == "student@example.test")] | length == 1' "$TUTOR_AUTH_TMP/mail.jsonl"

post_json "$teacher_jar" /auth/refresh
cp "$teacher_jar" "$TUTOR_AUTH_TMP/before-logout.cookies"
post_json "$teacher_jar" /auth/logout
test "$(curl -sS -b "$TUTOR_AUTH_TMP/before-logout.cookies" -o /dev/null \
  -w '%{http_code}' "$API_BASE/me")" = 401
```

После выхода сохранённая копия сессии теряет доступ к профилю и продлению.

## Интеграционные тесты

Проверка методов, путей и префикса OpenAPI входит в `go test ./...`
и запускается без PostgreSQL.

```bash
TUTOR_TEST_DATABASE_URL="$DATABASE_URL" go test -race -count=1 ./...
```

Дайте тестам DSN отдельного экземпляра PostgreSQL. Роль БД должна создавать
и удалять временные базы тестов. В каждой такой базе тесты применяют
миграции go-auth и приложения.

Проверяем лимиты, отказ ученику с тем же техническим правом, гонки выдачи
и принятия, сбой до сохранения ID аккаунта и сбой записи профиля. До завершения
привязки прикладные ручки возвращают `409`. Параллельные вызовы
`POST /api/1/me/complete-profile` завершаются одним профилем и одной связью.
На PostgreSQL 18.7 прошли 9 тестов с детектором гонок Go.
Отдельный тест проверяет, что приложение отклоняет привязку ученика,
если профиль преподавателя отсутствует.

Сквозной прогон подтвердил настройку роли, оба сценария входа и отзыв.
Пароли и токены сессий отсутствовали в обоих потоках вывода, коды и ссылки
из писем появлялись только в stdout.
