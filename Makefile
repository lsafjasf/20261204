# Prefer the pinned Go 1.24 toolchain when present; fall back to PATH go.
GO ?= $(shell if [ -x /home/hj/go124/go/bin/go ]; then echo /home/hj/go124/go/bin/go; else echo go; fi)
GOBIN ?= bin

.PHONY: all build test vet fmt demo check migrate-rollback serve clean

all: build

build:
	$(GO) build -o $(GOBIN)/contractgate ./cmd/contractgate

test:
	$(GO) test -count=1 ./...

test-race:
	$(GO) test -race -count=1 ./...

vet:
	$(GO) vet ./...

fmt:
	$(GO) fmt ./...

check: build
	$(GOBIN)/contractgate check

demo: build
	$(GOBIN)/contractgate demo

migrate-success: build
	$(GOBIN)/contractgate migrate --scenario success

migrate-rollback: build
	$(GOBIN)/contractgate migrate --scenario rollback

serve: build
	$(GOBIN)/contractgate serve --addr 127.0.0.1:18096

smoke: build
	bash scripts/demo.sh

clean:
	rm -rf $(GOBIN)
