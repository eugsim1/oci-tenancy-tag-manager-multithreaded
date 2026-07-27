.PHONY: build test test-race vet fmt check

build:
	go build -buildvcs=false -trimpath -o bin/ocitag ./cmd/ocitag
	go build -buildvcs=false -trimpath -o bin/ocitag-api ./cmd/ocitag-api

test:
	go test ./...

test-race:
	go test -race ./...

vet:
	go vet ./...

fmt:
	gofmt -w cmd internal

check:
	test -z "$$(gofmt -l cmd internal)"
	go vet ./...
	go test ./...
