# Downstream build targets. See CLAUDE.md for the workflow.
SHELL := bash
GO   ?= go
PNPM ?= pnpm
# Container engine; podman works too: make docker DOCKER=podman
DOCKER ?= docker

# Release version, from the nearest git tag (or the commit when untagged).
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -X main.version=$(VERSION)

.PHONY: build web test lint dev clean docker e2e

## build: web build + go build -> bin/downstream
build: web
	$(GO) build -ldflags "$(LDFLAGS)" -o bin/downstream ./cmd/downstream

## web: production build of the React app into web/dist (embedded by go build)
web: web/node_modules
	find web/dist -mindepth 1 ! -name .gitkeep -delete
	$(PNPM) -C web build

## test: all Go tests with the race detector
test:
	$(GO) test -race ./...

## lint: go vet, golangci-lint (including the e2e-tagged package), web typecheck and eslint
lint: web/node_modules
	$(GO) vet ./...
	$(GO) vet -tags e2e ./test/e2e/...
	golangci-lint run ./...
	golangci-lint run --build-tags e2e ./test/e2e/...
	$(PNPM) -C web run typecheck
	$(PNPM) -C web run lint

## docker: build the container image downstream:$(VERSION) and downstream:latest
docker:
	$(DOCKER) build --build-arg VERSION=$(VERSION) -t downstream:$(VERSION) -t downstream:latest .

## e2e: run the container end-to-end test against an image built by make docker
## (DOWNSTREAM_E2E_IMAGE overrides the image, default downstream:latest).
## The image must report VERSION, so run make docker on the same commit.
e2e:
	DOWNSTREAM_E2E_VERSION=$(VERSION) $(GO) test -tags e2e -count=1 -v -timeout 5m ./test/e2e/...

## dev: Go server with live reload (air) + Vite dev server proxying /api.
## Stops both when either exits or on Ctrl+C.
dev: web/node_modules
	@trap 'kill $$(jobs -p) 2>/dev/null; wait' EXIT; \
	$(GO) tool air & \
	$(PNPM) -C web dev & \
	wait -n

## clean: remove build output
clean:
	rm -rf bin tmp
	find web/dist -mindepth 1 ! -name .gitkeep -delete

web/node_modules: web/package.json web/pnpm-lock.yaml
	$(PNPM) -C web install --frozen-lockfile
	@touch $@
