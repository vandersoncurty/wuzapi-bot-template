GO ?= go
VERSION ?= $(shell cat VERSION 2>/dev/null || echo dev)
IMAGE ?= ghcr.io/vandersoncurty/wuzapi-bot-template
SHORT_SHA ?= $(shell git rev-parse --short=7 HEAD 2>/dev/null || echo local)
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: help build run test vet fmt tidy lint docker-build docker-run clean version-show version-bump-patch version-bump-minor version-bump-major

help:
	@echo "build               compile the bot into bin/bot"
	@echo "run                 run the bot locally"
	@echo "test                run the test suite"
	@echo "vet                 run go vet"
	@echo "fmt                 format the source tree"
	@echo "tidy                tidy go.mod/go.sum"
	@echo "lint                gofmt check + vet + test"
	@echo "docker-build        build the container image"
	@echo "docker-run          run the image with the local .env"
	@echo "version-show        show the current version"
	@echo "version-bump-patch  bump patch version (0.1.0 -> 0.1.1)"
	@echo "version-bump-minor  bump minor version (0.1.0 -> 0.2.0)"
	@echo "version-bump-major  bump major version (0.1.0 -> 1.0.0)"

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

# Versioning helpers (semantic versioning). Updates VERSION, commits and tags.
version-show:
	@cat VERSION

version-bump-%:
	@part=$*; \
	current=$$(cat VERSION); \
	major=$$(echo "$$current" | cut -d. -f1); \
	minor=$$(echo "$$current" | cut -d. -f2); \
	patch=$$(echo "$$current" | cut -d. -f3); \
	case "$$part" in \
		patch) patch=$$((patch + 1));; \
		minor) minor=$$((minor + 1)); patch=0;; \
		major) major=$$((major + 1)); minor=0; patch=0;; \
	esac; \
	new="$$major.$$minor.$$patch"; \
	echo "$$new" > VERSION; \
	git add VERSION; \
	git commit -m "chore: release v$$new"; \
	git tag "v$$new"; \
	@echo "Bumped to v$$new (remember: git push origin main --tags)"
