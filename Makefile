.PHONY: all build seed check plan repair validate switch serve test vet fmt clean

BIN := bin/indexhealth
ROOT ?= data
REPORTS ?= reports
ADDR ?= 127.0.0.1:8080

all: build

build:
	go build -o $(BIN) ./cmd/indexhealth

seed: build
	$(BIN) seed --root $(ROOT)

check: build
	$(BIN) check --root $(ROOT) --reports $(REPORTS)

plan: build
	$(BIN) plan --root $(ROOT) --reports $(REPORTS)

repair: build
	$(BIN) repair --all --root $(ROOT) --reports $(REPORTS)

validate: build
	$(BIN) validate --root $(ROOT) --reports $(REPORTS)

switch: build
	$(BIN) switch --root $(ROOT) --reports $(REPORTS)

serve: build
	$(BIN) serve --addr $(ADDR) --root $(ROOT) --reports $(REPORTS)

test:
	go test ./...

vet:
	go vet ./...

fmt:
	gofmt -w cmd internal

clean:
	rm -rf bin
