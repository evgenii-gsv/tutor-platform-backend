# Implementation Plan — Запуск приложения

`codex/002-app-deployment` · 6 декабря 2026 · [Спецификация](spec.md)

## Summary

Один Compose-проект описывает PostgreSQL, миграции и API. Локальный override публикует порты на loopback. Staging override подключает API к внешней Docker-сети Caddy. GitHub Actions проверяет Go-тесты и запуск контейнеров, затем разворачивает коммит через Docker Engine по SSH.

## Technical Context

- Go и go-auth берём из `go.mod`. Сборка включает CLI миграций go-auth.
- PostgreSQL 18 хранит данные в томах отдельных Compose-проектов. Staging закрепляет образ PostgreSQL по digest и хранит дампы в отдельном внешнем томе.
- Для проверки запуска используем существующий запрос `GET /api/1/auth/csrf-token`. Staging проверяет его внутри контейнера и через публичный HTTPS. PostgreSQL проходит отдельную проверку готовности.
- На `main` job тестирования предшествует job деплоя. Для PR запускаются только проверки.

## Constitution Check

- Модульный монолит остаётся единственным процессом приложения. CLI миграций использует тот же репозиторий и версию зависимостей.
- Точки входа получают конфигурацию отдельно для каждого окружения. Сборка зависимостей остаётся в `cmd/tutor-api`.
- Compose управляет запуском, а существующие функции применяют схему и открывают соединения с базой.
- Публичные маршруты и бизнес-правила сохраняют существующие контракты. PostgreSQL хранит прикладные данные.

## Project Structure

```text
Makefile
Dockerfile
.dockerignore
compose.yaml
compose.override.yaml
compose.staging.yaml
deploy/staging.sh
.github/workflows/backend.yml
README.md
specs/002-app-deployment/
```

[Обоснование решений](research.md) · [Данные окружений](data-model.md) · [Контракт запуска](contracts/compose.md) · [Инструкция](quickstart.md)
