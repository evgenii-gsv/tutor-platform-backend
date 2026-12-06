# Tasks — Запуск приложения

## Setup

- [x] T001 Ограничить контекст Docker-сборки в `.dockerignore`.

## Foundation

- [x] T002 Собрать `tutor-api` и CLI go-auth для контейнеров в `Dockerfile`.

## User Story 1 — Local run

Проверка — свежий Compose-проект доходит до HTTP 200 и сохраняет запись после перезапуска.

- [x] T003 [US1] Настроить PostgreSQL, миграции, API, проверки готовности и том в `compose.yaml`.
- [x] T004 [US1] Добавить конфигурацию API и loopback-порты в `compose.override.yaml`.

## User Story 2 — Local debug

Проверка — запуск `db` оставляет в Compose только PostgreSQL. API с хоста отвечает на HTTP-запрос.

- [x] T005 [US2] Проверить режим debug и команды Go из `specs/002-app-deployment/quickstart.md`.

## User Story 3 — Staging

Проверка — job тестов предшествует деплою, деплой применяет схему и ждёт API, повтор сохраняет данные.

- [x] T006 [US3] Задать обязательную конфигурацию staging и перезапуск сервисов в `compose.staging.yaml`.
- [x] T007 [US3] Написать последовательность сборки, миграций и запуска в `deploy/staging.sh`.
- [x] T008 [US3] Настроить тесты с PostgreSQL, проверку Compose и деплой из `main` в `.github/workflows/backend.yml`.

## Проверка и инструкция

- [x] T009 Добавить команды локального запуска и ссылку на staging в `README.md`.
- [x] T010 Проверить интеграционные тесты, первый запуск, повтор с сохранением данных и отказ при ошибке миграции по `specs/002-app-deployment/quickstart.md`.
- [x] T011 Добавить локальные команды в `Makefile` и проверить переход из run в debug и сохранение данных после stop.
- [x] T012 Подключить staging API к сети Caddy в `compose.staging.yaml` и проверить HTTPS до и после замены контейнера.
- [x] T013 Закрепить образ по SHA и тома staging в `compose.staging.yaml`. В `deploy/staging.sh` сохранять дамп до миграций и проверять сценарии отказа.
- [x] T014 Дождаться HTTP 200 через публичный HTTPS в `.github/workflows/backend.yml` и описать восстановление дампа в `specs/002-app-deployment/quickstart.md`.

## Зависимости

Контекст сборки предшествует образу. После готовности базового Compose можно независимо проверить debug и собрать staging override. Workflow зависит от staging-скрипта. Первый самостоятельный результат — local run.
