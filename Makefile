.DEFAULT_GOAL := help

GOPRIVATE ?= github.com/nimbus-all-cloud/*
VERSION   ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS   := -s -w -X github.com/nimbus-all-cloud/emulator/pkg/version.Current=$(VERSION)

.PHONY: help setup build test vet fmt-check install nx-verify verify clean

help:
	@echo "Nimbus CLI targets:"
	@echo "  build      Build the ./nimbus binary"
	@echo "  test       Run CLI unit and integration tests"
	@echo "  vet        Run go vet"
	@echo "  fmt-check  Verify Go formatting"
	@echo "  install    Install nimbus into GOPATH/bin"
	@echo "  verify     Run fmt-check, vet, test, and build"
	@echo "  clean      Remove built binaries"

setup:
	npm ci --no-audit --no-fund

build:
	GOPRIVATE=$(GOPRIVATE) go build -trimpath -ldflags="$(LDFLAGS)" -o nimbus ./cmd/nimbus

test:
	GOPRIVATE=$(GOPRIVATE) NIMBUS_AUTH=0 go test -count=1 ./...

vet:
	GOPRIVATE=$(GOPRIVATE) go vet ./...

fmt-check:
	@test -z "$$(gofmt -l .)" || { echo "unformatted files:"; gofmt -l .; exit 1; }

install:
	GOPRIVATE=$(GOPRIVATE) go install -trimpath -ldflags="$(LDFLAGS)" ./cmd/nimbus

nx-verify:
	npx nx run cli:verify

verify:
	@bash scripts/verify.sh

clean:
	rm -f nimbus
