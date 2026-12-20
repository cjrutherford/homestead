.PHONY: fuzz guide-build release deb test test-py test-go build lint lint-scripts coverage-floor catalog-digests staticcheck gosec vulncheck dashboard-install dashboard-build dashboard-test dashboard-e2e dashboard-embed install uninstall check

test: test-py test-go

test-py:
	python3 -m unittest discover -s tests -v

test-go:
	go test ./...

build:
	go build ./...

STATICCHECK_VERSION ?= 2026.1
GOVULNCHECK_VERSION ?= v1.1.4
GOSEC_VERSION ?= v2.30.0

lint: staticcheck gosec
	test -z "$$(gofmt -l cmd internal)"
	go vet ./...

# S532: checks are configured in staticcheck.conf.
staticcheck:
	go run honnef.co/go/tools/cmd/staticcheck@$(STATICCHECK_VERSION) ./...

# S539: security scan. Config (.gosec.json) allows the intended 0755 dirs and
# 0644 non-secret files; secrets are written 0600 and any wider mode still
# fails. -tests=false skips *_test.go. Rules excluded for the whole tree, each
# checked site by site in S539:
#   G101 hard-coded credentials: every hit is a token placeholder or secret
#        name constant ({{route_host}}, sys_sso_client_secret), never a value.
#   G104 unchecked errors: best-effort Close/Remove on read handles and failed
#        temp files; staticcheck covers the errors that matter.
#   G115 integer narrowing: sites are statfs sizes, ports validated 1-65535,
#        DNS wire fields and octet math on bounded values, never untrusted sizes.
#   G204 subprocess with variable: exec.Command never uses a shell; the binary
#        is a fixed name (docker, systemctl, tar) and args are daemon-built.
#   G304/G703 file path from variable: the owner API is root-equivalent by
#        design and paths are daemon-owned; untrusted archive entries are
#        validated where they are extracted (G305 sites carry their own note).
GOSEC_EXCLUDE = G101,G104,G115,G204,G304,G703
gosec:
	go run github.com/securego/gosec/v2/cmd/gosec@$(GOSEC_VERSION) -quiet -conf .gosec.json -tests=false -exclude=$(GOSEC_EXCLUDE) ./...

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

# Pin every pulled catalog image to its registry digest (ADR-068).
# Needs network access; review the resulting manifest diff.
catalog-digests:
	bash scripts/catalog-digests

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
RELEASE_COUNTER ?= 10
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

