.PHONY: test test-run go-check build host-test viewer-test serve

GO_DIRS := cmd internal loops schema $(wildcard *.go)

# make test: the package checks, the Go gate and the model-free layer of the
# skill evals. All run offline: the Go module is vendored. The live layer of
# the evals calls models and is not part of it (evals/README.md). It runs with
# a trap for a home, and fails when anything wrote in the Forma, Planar or
# Centurion home of it (tests/trap.py).
test:
	python3 tests/trap.py $(MAKE) test-run

test-run: go-check
	python3 -m unittest discover -s tests
	python3 -m unittest discover -s evals -t . -p 'test_*.py'

go-check:
	@test -z "$$(gofmt -l $(GO_DIRS))" || { gofmt -l $(GO_DIRS); exit 1; }
	go vet ./...
	go test -timeout 30m ./...

# make build: a static forma binary in bin/, with the licences of the
# third-party code in it beside it.
build:
	CGO_ENABLED=0 go build -trimpath -o bin/forma ./cmd/forma
	sh scripts/notices.sh bin/THIRD-PARTY-NOTICES.txt

host-test:
	@test -n "$(HOST_IMAGE)" || { echo 'Set HOST_IMAGE to a local image containing both hosts'; exit 2; }
	@docker run --rm --pull=never --network none --mount "type=bind,src=$(CURDIR),dst=/src,readonly" --entrypoint sh "$(HOST_IMAGE)" /src/tests/hosts.sh

# Override this path when testing a separate frontend worktree.
EXPLORER_DIR ?= ../forma-explorer

.PHONY: check-explorer build-explorer
check-explorer:
	@test -f "$(EXPLORER_DIR)/package.json" || { echo 'Set EXPLORER_DIR to the forma-explorer checkout'; exit 2; }

viewer-test: check-explorer
	@for file in internal/cli/testdata/serve/*.json; do cmp "$$file" "$(EXPLORER_DIR)/testdata/$${file##*/}" || exit 1; done
	cd "$(EXPLORER_DIR)" && npm ci --no-fund --no-audit && npm run typecheck && npm test && npm run build

serve: check-explorer
	@test -n "$(DIR)" || { echo 'Set DIR to a project folder'; exit 2; }
	cd "$(EXPLORER_DIR)" && npm ci --no-fund --no-audit && npm run build
	go run ./cmd/forma serve "$(DIR)" --page "$(EXPLORER_DIR)/dist"

# Package only the two public assets. Never embed a project or run index.
build-explorer: check-explorer
	cd "$(EXPLORER_DIR)" && npm ci --no-fund --no-audit && npm run build
	mkdir -p internal/cli/explorer_dist
	cp "$(EXPLORER_DIR)/dist/index.html" "$(EXPLORER_DIR)/dist/prototype.js" internal/cli/explorer_dist/
	CGO_ENABLED=0 go build -trimpath -tags explorer -o bin/forma ./cmd/forma
	sh scripts/notices.sh bin/THIRD-PARTY-NOTICES.txt "$(EXPLORER_DIR)/dist/THIRD-PARTY-NOTICES.txt"
