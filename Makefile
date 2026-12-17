.PHONY: fuzz guide-build release deb test test-py test-go build lint lint-scripts coverage-floor staticcheck vulncheck dashboard-install dashboard-build dashboard-test dashboard-e2e dashboard-embed install uninstall check

test: test-py test-go

test-py:
	python3 -m unittest discover -s tests -v

test-go:
	go test ./...

build:
	go build ./...

STATICCHECK_VERSION ?= 2026.1
GOVULNCHECK_VERSION ?= v1.1.4

lint: staticcheck
	test -z "$$(gofmt -l cmd internal)"
	go vet ./...

# S532: checks are configured in staticcheck.conf.
staticcheck:
	go run honnef.co/go/tools/cmd/staticcheck@$(STATICCHECK_VERSION) ./...

# S535: native fuzz targets, pkg:FuzzName, each run for FUZZTIME.
FUZZTIME ?= 30s
FUZZ_TARGETS = \
	sso:FuzzParseJWKS \
	everything:FuzzParseJWK \
	craft:FuzzScanArchive \
	docker:FuzzHostnameValidate \
	docker:FuzzValidateCertPair \
	desired:FuzzParseExport \
	router:FuzzParseConnectorConfig \
	cert:FuzzParseRetryAfter

fuzz:
	@set -e; for t in $(FUZZ_TARGETS); do \
		echo "== fuzz $$t"; \
		go test ./internal/$${t%%:*} -run '^$$' -fuzz "^$${t##*:}\$$" -fuzztime $(FUZZTIME); \
	done

# S532: fails when the code reaches a known vulnerability in Go or a module.
vulncheck:
	go run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION) ./...

coverage-floor:
	bash scripts/coverage-floor.sh

lint-scripts:
	bash -n scripts/acceptance.sh
	bash -n scripts/bootstrap.sh
	bash -n scripts/build-deb.sh
	bash -n scripts/coverage-floor.sh
	bash -n scripts/install-systemd.sh
	bash -n scripts/recover-control-plane.sh
	bash -n scripts/uninstall-systemd.sh
	bash -n scripts/factory-reset.sh
	bash -n scripts/provision-layout.sh
	bash -n scripts/craft-manifest.sh
	bash -n scripts/sign-craft-manifest.sh
	bash -n scripts/craft-header-check.sh
	bash -n scripts/everything/gate/run_compose_check.sh

acceptance:
	sudo ./scripts/acceptance.sh

bootstrap:
	sudo ./scripts/bootstrap.sh

install:
	sudo ./scripts/install-systemd.sh

uninstall:
	sudo ./scripts/uninstall-systemd.sh

recover:
	sudo ./scripts/recover-control-plane.sh

dashboard-install:
	cd dashboard && pnpm install --frozen-lockfile

dashboard-build:
	cd dashboard && pnpm build

dashboard-test:
	cd dashboard && pnpm exec ng test --watch=false

# Browser smoke test (S536): builds the embedded daemon to a temp path, then
# Playwright drives the real dashboard against a throwaway instance of it.
E2E_SERVER ?= $(CURDIR)/bin/homestead-server-e2e
dashboard-e2e: dashboard-build dashboard-embed guide-build
	go build -tags embeddash -o $(E2E_SERVER) ./cmd/homestead-server
	cd dashboard && HOMESTEAD_E2E_SERVER=$(E2E_SERVER) pnpm exec playwright test

# Owner guide (S494): docs/guide/*.md -> internal/guide/dist, embedded with
# -tags embeddash. Stdlib-only Python; no network.
guide-build:
	python3 -I scripts/guide/build.py

dashboard-embed:
	test -d dashboard/dist/homestead-dashboard/browser || (echo "run make dashboard-build first" >&2; exit 1)
	rm -rf internal/dashboard/dist
	mkdir -p internal/dashboard/dist
	cp -r dashboard/dist/homestead-dashboard/browser/. internal/dashboard/dist/

check: lint build test

# Release build (S332). VERSION is the single version source. Raise
# RELEASE_COUNTER with every release (ADR-025 rollback protection).
# Signing is offline and manual: this target never touches a key.
VERSION := $(shell cat VERSION)
RELEASE_COUNTER ?= 9
RELEASE_DIR := dist/release
# Production release public key (S493): the .pub file from
# scripts/release/keygen.sh. Defaults to release/release.pub when that file
# exists; empty keeps the placeholder key.
RELEASE_PUBLIC_KEY_FILE ?= $(wildcard release/release.pub)
RELEASE_PUBLIC_KEY := $(if $(RELEASE_PUBLIC_KEY_FILE),$(shell tail -n 1 $(RELEASE_PUBLIC_KEY_FILE)))

release: dashboard-build dashboard-embed guide-build
	rm -rf $(RELEASE_DIR)
	mkdir -p $(RELEASE_DIR)
	for arch in amd64 arm64; do \
	  for bin in homestead-server homesteadctl; do \
	    CGO_ENABLED=0 GOOS=linux GOARCH=$$arch go build -tags embeddash -trimpath \
	      -ldflags "-s -w -X homestead/internal/version.Version=$(VERSION)$(if $(RELEASE_PUBLIC_KEY), -X homestead/internal/release.ReleasePublicKey=$(RELEASE_PUBLIC_KEY))" \
	      -o $(RELEASE_DIR)/$$bin-linux-$$arch ./cmd/$$bin || exit 1; \
	  done; \
	done
	{ echo "version=$(VERSION)"; echo "counter=$(RELEASE_COUNTER)"; \
	  cd $(RELEASE_DIR) && sha256sum homestead-server-linux-* homesteadctl-linux-*; } > $(RELEASE_DIR)/SHA256SUMS.tmp
	mv $(RELEASE_DIR)/SHA256SUMS.tmp $(RELEASE_DIR)/SHA256SUMS

# Local-install Debian packages (S509). The package version includes a
# Debian revision; maintainer metadata is supplied by the build owner.
DEB_REVISION ?= 1
DEB_OUTPUT_DIR ?= dist/deb

deb: release
	DEB_MAINTAINER="$(DEB_MAINTAINER)" DEB_REVISION="$(DEB_REVISION)" ./scripts/build-deb.sh amd64 $(RELEASE_DIR) $(DEB_OUTPUT_DIR)
	DEB_MAINTAINER="$(DEB_MAINTAINER)" DEB_REVISION="$(DEB_REVISION)" ./scripts/build-deb.sh arm64 $(RELEASE_DIR) $(DEB_OUTPUT_DIR)
	cd $(DEB_OUTPUT_DIR) && sha256sum homestead_$(VERSION)-$(DEB_REVISION)_amd64.deb homestead_$(VERSION)-$(DEB_REVISION)_arm64.deb > SHA256SUMS

