.PHONY: test go-check build host-test

GO_DIRS := cmd internal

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
