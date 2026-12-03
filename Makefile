.PHONY: all build seed audit resolve export-json export-csv demo serve mock test vet fmt clean

BIN := bin/license-audit
ROOT ?= data
ADDR ?= 127.0.0.1:8090
MOCK_ADDR ?= 127.0.0.1:8091
AUDIT_AT ?= 2026-12-04T02:00:00Z

all: build

build:
	go build -o $(BIN) ./cmd/license-audit

demo:
	bash scripts/demo.sh

seed: build
	$(BIN) seed --root $(ROOT)

audit: build
	$(BIN) audit --root $(ROOT) --at $(AUDIT_AT)

resolve: build
	$(BIN) resolve --all --root $(ROOT)

export-json: build
	$(BIN) export --root $(ROOT) --format json --at $(AUDIT_AT)

export-csv: build
	$(BIN) export --root $(ROOT) --format csv --at $(AUDIT_AT)

serve: build
	$(BIN) serve --addr $(ADDR) --root $(ROOT)

mock: build
	$(BIN) mock serve --addr $(MOCK_ADDR) --root $(ROOT)

test:
	go test ./...

vet:
	go vet ./...

fmt:
	gofmt -w cmd internal

clean:
	rm -rf bin
