# Проверка интеграции go-auth через API

Запускайте после реализации из корня проекта. Понадобятся Go 1.27.x с
актуальным патчем, Docker, curl, jq и openssl. Сверяемся с [контрактом](contracts/openapi.yaml)
и [этапами плана](plan.md). Потоки проходят через HTTP и тестовый журнал.

## Проверить закреплённый тег

Перед реализацией проверяем в отдельной PostgreSQL:

1. Миграции, конфигурацию cookie, регистрацию преподавателя с кодом,
   сессии и точные ответы версии go-auth.
2. Создание технической роли с `goauth.app.invites.create`, присвоение её
   через `DefaultRoleSlug` и прямой вызов `Invite.CreateInvite` с реальной
   сессией из тестового стенда. Отдельно проверяем отказ аккаунту без
   этого права.
3. Одно письмо ученику, принятие и отдельный вход. Проверяем поведение при
   отказе лог-адаптера и повторе создания приглашения по одному адресу.
4. Сбой после фиксации аккаунта в go-auth до записи subject. Проверяем
   доступные оператору сведения о происхождении аккаунта. Они нужны
   для безопасной сверки. Один email подтверждением привязки не служит.
5. Продление, старый refresh, выход и отзыв всех сессий. Защищённые ручки
   отклоняют отозванную сессию.

## Запустить после реализации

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
export HTTP_ADDR='127.0.0.1:8080'
export MAIL_LOG_PATH="$TUTOR_AUTH_TMP/mail.jsonl"
export GOAUTH_SECRET="$(openssl rand -hex 32)"
go tool goauth migrate --driver postgres --dsn "$DATABASE_URL"
go run ./cmd/tutor-api migrate
```

Перед запуском подготовьте роль `DefaultRoleSlug` и установите только
`goauth.app.invites.create` через процедуру начальной настройки из проверки
тега. Эта процедура выполняется отдельно от публичного сервиса. Затем
запустите `go run ./cmd/tutor-api serve` в отдельном терминале с теми же
переменными окружения. Для запросов используйте отдельные cookie jar.

```bash
teacher_jar="$TUTOR_AUTH_TMP/teacher.cookies"
student_jar="$TUTOR_AUTH_TMP/student.cookies"

post_json() {
  local jar="$1" route="$2" csrf
  shift 2
  csrf="$(curl -fsS -b "$jar" -c "$jar" "$APP_ORIGIN/auth/csrf-token" | jq -er .token)" || return
  curl -fsS -b "$jar" -c "$jar" -X POST -H "Origin: $APP_ORIGIN" \
    -H "X-CSRF-Token: $csrf" -H 'Content-Type: application/json' "$@" "$APP_ORIGIN$route"
}
```

Функция получает CSRF заново перед каждым запросом. Cookie jar сохраняет
ротацию cookies во время входа и продления.

## Преподаватель и ученик

```bash
post_json "$teacher_jar" /auth/register \
  -d '{"email":"teacher@example.test","first_name":"Анна","last_name":"Иванова","password":"Tutor local teacher passphrase 42"}'
```

Возьмите код преподавателя из `$MAIL_LOG_PATH` и положите в переменную
`teacher_code`. Проверьте, что вход до подтверждения не открывает `GET /me`.

```bash
jq -nc --arg code "$teacher_code" '{code:$code}' |
  post_json "$teacher_jar" /auth/verify-email --data-binary @-

post_json "$teacher_jar" /auth/login \
  -d '{"email":"teacher@example.test","password":"Tutor local teacher passphrase 42"}'

teacher_id="$(curl -fsS -b "$teacher_jar" -c "$teacher_jar" "$APP_ORIGIN/me" |
  jq -er 'select(.role == "teacher") | .user_id')"

post_json "$teacher_jar" /student-invitations \
  -d '{"email":"student@example.test","first_name":"Иван","last_name":"Петров"}'
```

Возьмите токен из ссылки ученика в журнале и положите в переменную
`invite_token`. Одного письма достаточно.

```bash
jq -nc --arg token "$invite_token" '{token:$token,password:"Tutor local student passphrase 42"}' |
  post_json "$student_jar" /student-invitations/accept --data-binary @-

post_json "$student_jar" /auth/login \
  -d '{"email":"student@example.test","password":"Tutor local student passphrase 42"}'

curl -fsS -b "$student_jar" -c "$student_jar" "$APP_ORIGIN/me" |
  jq -e --arg teacher "$teacher_id" \
    '.role == "student" and .teacher_id == $teacher and .first_name == "Иван" and .last_name == "Петров"'
jq -se '[.[] | select(.recipient == "student@example.test")] | length == 1' "$MAIL_LOG_PATH"

post_json "$teacher_jar" /auth/refresh
cp "$teacher_jar" "$TUTOR_AUTH_TMP/before-logout.cookies"
post_json "$teacher_jar" /auth/logout
test "$(curl -sS -b "$TUTOR_AUTH_TMP/before-logout.cookies" -o /dev/null \
  -w '%{http_code}' "$APP_ORIGIN/me")" = 401
```

После выхода и сохранённая копия сессии теряет доступ к профилю.
Интеграционными тестами на PostgreSQL проверяем отказ `403` ученику,
закрытые административные маршруты, параллельное принятие и сбой почты.
Для сбоя после фиксации аккаунта используем две точки:

1. До сохранения subject. Прикладные ручки возвращают `409` до сверки.
2. После сохранения subject и до записи профиля. Подтверждённый пользователь
   вызывает `POST /me/complete-profile`. Параллельные повторы создают один
   профиль и одну связь ученика.
