.DEFAULT_GOAL := help

.PHONY: help fmt test vet lint check build run up down restart logs ps

help:
	@echo "Available targets:"
	@echo "  make up       - build and start app + db with Docker Compose"
	@echo "  make down     - stop Docker Compose services"
	@echo "  make restart  - restart Docker Compose services"
	@echo "  make logs     - follow app logs"
	@echo "  make ps       - show Docker Compose services"
	@echo "  make run      - run app locally; requires PostgreSQL and DATABASE_URL"
	@echo "  make build    - build local app binary"
	@echo "  make check    - run fmt, test, vet, lint"

fmt:
	gofmt -w cmd internal

test:
	go test ./...

vet:
	go vet ./...

lint:
	golangci-lint run ./...

check: fmt test vet lint

build:
	go build -o bin/log-parser ./cmd/app

run:
	go run ./cmd/app

up:
	docker compose up -d --build

down:
	docker compose down

restart: down up

logs:
	docker compose logs -f app

ps:
	docker compose ps
