.PHONY: test bench vet build check-arch check-ops verify run

VERSION ?= dev
SHA ?= $(shell git rev-parse --short=12 HEAD 2>/dev/null || echo dev)
LDFLAGS := -s -w -X github.com/zzqDeco/llm2zeta/internal/adapter/cli.BuildVersion=$(VERSION) -X github.com/zzqDeco/llm2zeta/internal/adapter/cli.BuildSHA=$(SHA)

test:
	go test -race -v ./...

bench:
	go test -run=^$$ -bench=. -benchmem ./...

vet:
	go vet ./...

build:
	mkdir -p bin
	go build -trimpath -ldflags="$(LDFLAGS)" -o bin/llm2zeta ./cmd/llm2zeta

check-arch:
	bash ops/check-architecture.sh

check-ops:
	python3 ops/test_manifest.py
	python3 ops/test_homebrew_formula.py
	python3 ops/test_eval_zeta1.py
	bash ops/check-compose.sh
	bash -n ops/check-architecture.sh ops/check-compose.sh

verify: check-arch vet test build check-ops

run:
	go run ./cmd/llm2zeta serve
