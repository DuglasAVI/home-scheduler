.PHONY: dev test test-unit test-integration test-e2e frontend-build frontend-test compose-config

dev:
	docker compose --env-file .env -f docker-compose.yml -f docker-compose.override.yml up -d db
	set -a; . ./.env; set +a; cd web && npm run dev

frontend-build:
	cd web && npm ci && npm run build

frontend-test:
	cd web && npm ci && npm test -- --run

test-unit: frontend-test frontend-build
	go test ./...

test-integration:
	go test -tags=integration -p 1 ./...

test-e2e:
	go test -tags=e2e -count=1 -p 1 ./e2e/...

test: test-unit test-integration test-e2e

compose-config:
	docker compose --env-file .env.example -f docker-compose.yml config --quiet
