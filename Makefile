COMPOSE := docker compose -f compose.yaml -f compose.override.yaml

.PHONY: help run debug stop status logs

help:
	@printf '%s\n' \
		'make run     Start the API and PostgreSQL, including migrations' \
		'make debug   Run only PostgreSQL, leaving the API port free' \
		'make stop    Stop the Compose stack and keep PostgreSQL data' \
		'make status  Show containers and their state' \
		'make logs    Follow local container logs'

run:
	$(COMPOSE) up --build --wait --wait-timeout 120

debug:
	$(COMPOSE) stop api migrate
	$(COMPOSE) up --wait --wait-timeout 120 db

stop:
	$(COMPOSE) down

status:
	$(COMPOSE) ps -a

logs:
	$(COMPOSE) logs --follow --tail=100
