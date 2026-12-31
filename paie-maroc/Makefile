.PHONY: dev test test-lite lint build clean postgres e2e e2e-clean e2e-perf e2e-resilience e2e-windows e2e-native shot audit-layout \
	upgrade-audit upgrade-audit-db upgrade-audit-mixed upgrade-audit-package upgrade-audit-update upgrade-fixtures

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

# Light everyday check: Go packages one at a time (one test PostgreSQL at
# once), no race detector, then Vitest (one worker by default). `make test`
# stays the full check before a release.
test-lite: postgres
	PAIEMAROC_PG_ARCHIVE=$(PG_ARCHIVE) go test -p 1 ./...
	cd frontend && npm test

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

# Local end-to-end suite (this Mac only): builds a -tags dev,e2e binary into a
# temp dir, runs e2e/specs with fresh PostgreSQL clusters, the relay Worker
# (wrangler dev --local) and a fake update server, then tears everything down.
# PAIEMAROC_PG_BIN must point to PostgreSQL 17 binaries (see e2e/README.md).
e2e:
	./e2e/heavy.sh ./e2e/run.sh $(SPEC)

# Performance (perf) and resilience/soak suites: never part of `make e2e`.
# Results in e2e/perf/results/, budgets in e2e/perf/budgets.json (e2e/README.md,
# « Performance & résilience »). Own Go cache, deleted at the end.
E2E_PERF_GOCACHE ?= $(or $(TMPDIR),/tmp)/paie-gocache-perf
e2e-perf:
	E2E_GOCACHE=$(E2E_PERF_GOCACHE) ./e2e/heavy.sh ./e2e/run.sh perf

e2e-resilience:
	E2E_GOCACHE=$(E2E_PERF_GOCACHE) ./e2e/heavy.sh ./e2e/run.sh resilience

# Windows install/self-healing matrix on a real PC over SSH (e2e/windows/run.sh):
#   WIN_HOST=… WIN_USER=… WIN_PASSWORD=… [WIN_EXE=RadexPaieRH.exe] make e2e-windows [PHASE=matrix|profile|install|update] [SCENARIOS=a,b]
e2e-windows:
	./e2e/windows/run.sh $(or $(PHASE),matrix) $(SCENARIOS)

# Native smoke on this Mac (e2e/native/README.md): production-tag bundle in the
# real WKWebView, driven through Accessibility (native sheets, file picker).
#   make e2e-native            [APP=/path/to/Some.app]
e2e-native:
	./e2e/heavy.sh ./e2e/native/run.sh

# Screenshot one screen of the browser demo at 1100 / 1440 px and run the
# layout inspector:  make shot PAGE=hrdocs ARGS="--sidebar=closed --lang=fr,ar"
shot:
	./e2e/heavy.sh node e2e/shot.mjs --page=$(or $(PAGE),overview) $(ARGS)

# Layout audit of every demo state (frontend/scripts/layout-audit.mjs).
audit-layout:
	./e2e/heavy.sh npm --prefix frontend run audit:layout -- $(ARGS)

# Upgrade safety (e2e/upgrade, e2e/README.md « Upgrade safety »): run before
# every release against the previous one. N = working tree, N-1 = newest tag
# (UPGRADE_PREV), N-2 = the tag before (UPGRADE_PREV2=none skips it);
# UPGRADE_TAG=vX.Y.Z also checks that release's GitHub assets.
upgrade-audit:
	./e2e/heavy.sh ./e2e/upgrade/run.sh all
upgrade-audit-db:
	./e2e/heavy.sh ./e2e/upgrade/run.sh db
upgrade-audit-mixed:
	./e2e/heavy.sh ./e2e/upgrade/run.sh mixed
upgrade-audit-update:
	./e2e/heavy.sh ./e2e/upgrade/run.sh update
upgrade-audit-package:
	./e2e/upgrade/run.sh package
# Data-dir fixture of a released version (once per release, after tagging):
#   make upgrade-fixtures VERSIONS="0.5.34"
upgrade-fixtures:
	./e2e/heavy.sh ./e2e/upgrade/run.sh fixtures $(VERSIONS)

# Stops processes / clusters left by an e2e run killed with SIGKILL.
e2e-clean:
	./e2e/run.sh --cleanup
