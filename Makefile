.PHONY: all build test vet fmt demo clean

GO ?= go

all: build test

build:
	$(GO) build ./...

vet:
	$(GO) vet ./...

fmt:
	$(GO) fmt ./...

test:
	$(GO) test ./...

demo: build
	bash scripts/demo.sh

clean:
	rm -rf bin
