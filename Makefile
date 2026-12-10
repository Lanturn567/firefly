.PHONY: db migrate seed run test fmt
export DEV_MODE ?= true
export DATABASE_URL ?= postgres://firefly:firefly_local@127.0.0.1:5432/firefly?sslmode=disable
db:
	docker compose up -d --wait
migrate:
	go run ./cmd/db migrate
seed:
	go run ./cmd/db seed
run:
	go run ./cmd/server
test:
	go test -race ./...
fmt:
	gofmt -w cmd internal migrations web
