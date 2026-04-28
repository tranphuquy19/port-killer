SHELL := /bin/bash

VERSION ?= dev
BIN     := bin/port-killer
ADDR    ?= 127.0.0.1:7777

# Release targets: <OS>/<ARCH>[/VARIANT]
TARGETS := \
  linux/amd64 \
  linux/arm64 \
  linux/arm/v7 \
  darwin/amd64 \
  darwin/arm64 \
  windows/amd64 \
  windows/arm64

DOCKER  ?= docker

.PHONY: build run dev clean release dist help

help:
	@echo "make build     # build host-native binary → ./bin/port-killer"
	@echo "make run       # build then run on $(ADDR)"
	@echo "make release   # build all $(words $(TARGETS)) targets → ./dist/"
	@echo "make dist      # like 'release' plus tarballs/zips"
	@echo "make dev       # interactive Go shell inside Docker"

# ---- single host build ----
build:
	DOCKER_BUILDKIT=1 $(DOCKER) build \
	  --build-arg VERSION=$(VERSION) \
	  --target export --output ./bin .

run: build
	./$(BIN) -addr $(ADDR)

# ---- cross-platform release ----
release:
	@mkdir -p dist
	@for triple in $(TARGETS); do \
	  os=$${triple%%/*}; rest=$${triple#*/}; \
	  arch=$${rest%%/*}; \
	  variant=""; case "$$rest" in */*) variant=$${rest#*/} ;; esac; \
	  outdir="dist/$$os-$$arch$${variant:+-$$variant}"; \
	  mkdir -p $$outdir; \
	  echo "→ building $$os/$$arch$${variant:+/$$variant}"; \
	  DOCKER_BUILDKIT=1 $(DOCKER) build \
	    --build-arg VERSION=$(VERSION) \
	    --build-arg TARGETOS=$$os \
	    --build-arg TARGETARCH=$$arch \
	    --build-arg TARGETVARIANT=$$variant \
	    --target export --output $$outdir . > /dev/null || exit 1; \
	done

dist: release
	@cd dist && for d in */; do \
	  d=$${d%/}; \
	  case "$$d" in \
	    windows*) zip -qr "$$d-$(VERSION).zip" "$$d"; echo "  packed $$d-$(VERSION).zip" ;; \
	    *)        tar -czf "$$d-$(VERSION).tar.gz" "$$d"; echo "  packed $$d-$(VERSION).tar.gz" ;; \
	  esac; \
	done

# ---- ad-hoc dev shell ----
dev:
	$(DOCKER) run --rm -it -v "$$PWD":/src -w /src golang:1.23-alpine sh

clean:
	rm -rf ./bin ./dist
