BINARY := candy
CMD := ./cmd/candy
VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
COMMIT := $(shell git rev-parse --short HEAD 2>/dev/null || echo "none")
DATE := $(shell date -u +%Y-%m-%dT%H:%M:%SZ)

LDFLAGS := -X 'main.version=$(VERSION)' \
           -X 'main.commit=$(COMMIT)' \
           -X 'main.date=$(DATE)'

.PHONY: all build clean fmt lint test

all: build

build:
	go build -ldflags "$(LDFLAGS)" -o $(BINARY) $(CMD)

clean:
	rm -f $(BINARY)
	rm -rf output/

fmt:
	go fmt ./...

lint:
	golangci-lint run ./...

test:
	go test -race -count=1 ./...
