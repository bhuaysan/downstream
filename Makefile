# Downstream build targets. See CLAUDE.md for the workflow.
SHELL := bash
GO   ?= go
PNPM ?= pnpm

.PHONY: build web test lint dev clean

## build: web build + go build -> bin/downstream
build: web
	$(GO) build -o bin/downstream ./cmd/downstream

## web: production build of the React app into web/dist (embedded by go build)
web: web/node_modules
	find web/dist -mindepth 1 ! -name .gitkeep -delete
	$(PNPM) -C web build

## test: all Go tests with the race detector
test:
	$(GO) test -race ./...

## lint: go vet, golangci-lint, web typecheck and eslint
lint: web/node_modules
	$(GO) vet ./...
	golangci-lint run ./...
	$(PNPM) -C web run typecheck
	$(PNPM) -C web run lint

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
