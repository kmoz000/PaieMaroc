.PHONY: dev test lint build clean postgres

# Dev and tests use the pinned PostgreSQL archive in build/postgres
# (`make postgres` downloads it once, SHA-256 checked).
PG_ARCHIVE := $(CURDIR)/build/postgres/$(if $(filter Darwin,$(shell uname -s)),postgres-darwin.txz,postgres-linux-x86_64.txz)

postgres:
	go run ./scripts/fetchpostgres -out build/postgres

dev: postgres
	PAIEMAROC_PG_ARCHIVE=$(PG_ARCHIVE) wails dev

test: postgres
	PAIEMAROC_PG_ARCHIVE=$(PG_ARCHIVE) go test -race ./...
	cd frontend && npm test
	cd frontend && npm run build

lint:
	test -z "$$(gofmt -l .)"
	go vet ./...
	cd frontend && npm audit --audit-level=moderate
	cd frontend && npm test
	cd frontend && npm run build

build: postgres
	wails build -clean

clean:
	go clean -testcache
	rm -rf build/bin frontend/dist
