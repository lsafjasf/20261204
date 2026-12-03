GO ?= go

.PHONY: build test vet fmt run init recompute verify demo clean

build:
	$(GO) build ./...

test:
	$(GO) test -count=1 ./...

race:
	$(GO) test -race -count=1 ./...

vet:
	$(GO) vet ./...

fmt:
	$(GO) fmt ./...

init:
	$(GO) run . init

recompute:
	$(GO) run . recompute --spec v2

verify:
	$(GO) run . verify

run:
	$(GO) run . serve --addr :8080

demo:
	bash scripts/demo.sh

clean:
	rm -f fieldnormalizer /tmp/fieldnormalizer-demo
