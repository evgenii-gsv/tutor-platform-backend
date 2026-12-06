# Решения по запуску приложения

## Compose

Общие сервисы объявляем в `compose.yaml`. Compose автоматически читает локальный override. Для staging передаём отдельный override явно, поэтому порты локальной базы в него не попадают. Режим debug выбирает сервис базы по имени. [Наложение файлов Compose](https://docs.docker.com/compose/how-tos/multiple-compose-files/merge/)

Caddy и API staging используют общую внешнюю сеть. Caddy находит API по сетевому имени после замены контейнера. API и миграции обращаются к PostgreSQL по имени `db` в сети проекта. [Сети Compose](https://docs.docker.com/compose/how-tos/networking/#connecting-multiple-compose-projects)

Compose ждёт PostgreSQL перед запуском миграций. Сначала CLI go-auth применяет свою схему, затем `tutor-api migrate` проверяет её и применяет SQL проекта. В local run API ждёт успешного завершения контейнера миграций. На staging скрипт собирает образ с тегом по SHA и останавливает API на время дампа и миграций. [Порядок запуска сервисов](https://docs.docker.com/compose/how-tos/startup-order/)

Монтируем том PostgreSQL 18 в `/var/lib/postgresql`. Сервер хранит данные в подкаталоге по версии, и повторное создание контейнера подключает тот же том. На staging отдельно монтируем внешний том для дампов и проверяем список объектов перед переименованием файла. [Официальный образ PostgreSQL](https://hub.docker.com/_/postgres) · [Резервное копирование PostgreSQL](https://www.postgresql.org/docs/18/backup-dump.html)

## Деплой

Запускаем CI на GitHub-hosted runner с отдельным PostgreSQL. Job деплоя подключает Docker CLI к Docker Engine через SSH, передавая исходники для сборки из проверенного checkout. Это даёт сборку для архитектуры машины без отдельного реестра заказных образов. Доступ к SSH и параметры Compose берём из окружения GitHub Actions. [Docker Engine через SSH](https://docs.docker.com/engine/security/protect-access/#use-ssh-to-protect-the-docker-daemon-socket)

Группа concurrency для `main` сериализует прогоны целиком. Перед обновлением job сверяет SHA с текущей вершиной ветки, чтобы старый повтор не откатил staging. [Параллельность GitHub Actions](https://docs.github.com/en/actions/how-tos/write-workflows/choose-when-workflows-run/control-workflow-concurrency)
