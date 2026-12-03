GO ?= go

.PHONY: build test race vet fmt demo clean

build:
	$(GO) build -o bin/kbtestgen .

test:
	$(GO) test -count=1 ./...

race:
	$(GO) test -race -count=1 ./...

vet:
	$(GO) vet ./...

fmt:
	$(GO) fmt ./...

serve:
	$(GO) run . serve --addr 127.0.0.1:8080

demo:
	bash scripts/demo.sh

clean:
	rm -rf bin data
