GO ?= go
VERSION ?= $(shell cat VERSION 2>/dev/null || echo dev)
IMAGE ?= ghcr.io/vandersoncurty/wuzapi-bot-template
SHORT_SHA ?= $(shell git rev-parse --short=7 HEAD 2>/dev/null || echo local)
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: help build run test vet fmt tidy lint docker-build docker-run clean

help:
	@echo "build        compile the bot into bin/bot"
	@echo "run          run the bot locally"
	@echo "test         run the test suite"
	@echo "vet          run go vet"
	@echo "fmt          format the source tree"
	@echo "tidy         tidy go.mod/go.sum"
	@echo "lint         gofmt check + vet + test"
	@echo "docker-build build the container image"
	@echo "docker-run   run the image with the local .env"

build:
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o bin/bot ./cmd/bot

run:
	$(GO) run ./cmd/bot

test:
	$(GO) test ./...

vet:
	$(GO) vet ./...

fmt:
	gofmt -w .

tidy:
	$(GO) mod tidy

lint:
	@test -z "$$(gofmt -l .)" || (echo "gofmt needed:"; gofmt -l .; exit 1)
	$(GO) vet ./...
	$(GO) test ./...

docker-build:
	docker build --build-arg VERSION=$(VERSION) -t $(IMAGE):$(VERSION) -t $(IMAGE):sha-$(SHORT_SHA) .

docker-run:
	docker run --rm --env-file .env -p 8080:8080 -p 8081:8081 -v bot-data:/data $(IMAGE):$(VERSION)

clean:
	rm -rf bin
