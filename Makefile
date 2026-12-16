.PHONY: test go-check build host-test viewer-test viewer serve

GO_DIRS := cmd internal $(wildcard *.go)

# make test: the package checks and the Go gate. Both run offline: kdl-go
# is vendored.
test: go-check
	python3 -m unittest discover -s tests

go-check:
	@test -z "$$(gofmt -l $(GO_DIRS))" || { gofmt -l $(GO_DIRS); exit 1; }
	go vet ./...
	go test ./...

# make build: a static forma binary in bin/.
build:
	CGO_ENABLED=0 go build -trimpath -o bin/forma ./cmd/forma

host-test:
	@test -n "$(HOST_IMAGE)" || { echo 'Set HOST_IMAGE to a local image containing both hosts'; exit 2; }
	@docker run --rm --pull=never --network none --mount "type=bind,src=$(CURDIR),dst=/src,readonly" --entrypoint sh "$(HOST_IMAGE)" /src/tests/hosts.sh

# make viewer-test: the viewer's type check, tests and build. It needs Node
# and fetches the pinned packages in viewer/package-lock.json, so it is not
# part of make test.
viewer-test:
	cd viewer && npm ci --no-fund --no-audit && npm run typecheck && npm test && npm run build

# make viewer DIR=<system or project folder>: write its graph and serve the
# viewer on 127.0.0.1 with it.
viewer:
	@test -n "$(DIR)" || { echo 'Set DIR to a system or project folder'; exit 2; }
	go run ./cmd/forma graph "$(DIR)" --out viewer/public/graph.json
	cd viewer && npm run dev

# make serve DIR=<project folder>: build the page and serve it with the
# project's architecture graph, on 127.0.0.1:7457. It needs Node.
serve:
	@test -n "$(DIR)" || { echo 'Set DIR to a project folder'; exit 2; }
	cd viewer && npm ci --no-fund --no-audit && npm run build
	go run ./cmd/forma serve "$(DIR)" --page viewer/dist
