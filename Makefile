VERSION ?= 0.x-pre
NATIVE_GOOS := $(shell cd backend && go env GOHOSTOS)
NATIVE_GOARCH := $(shell cd backend && go env GOHOSTARCH)
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: frontend backend build test check dev release release-arm64
frontend:
	cd frontend && npm ci && npm run build
backend:
	cd backend && GOPROXY=off GOFLAGS=-mod=mod go build -trimpath -ldflags="$(LDFLAGS)" -o ../mcpanel ./cmd/mcpanel
build: frontend backend
test:
	cd backend && GOPROXY=off GOFLAGS=-mod=mod go vet ./... && GOPROXY=off GOFLAGS=-mod=mod go test ./...
	cd frontend && npm run lint && npm run test
# everything: tests + frontend lint + production audit + no third-party Go modules
check: test
	cd frontend && npm run licenses && npm audit --omit=dev
	@! grep -q '^require' backend/go.mod || (echo "Go dependencies found; review them"; exit 1)
dev: build ; ./mcpanel serve -dev

# Native Linux build: on ARM64 hosts this produces ARM64, on amd64 hosts amd64.
release: frontend
	@test "$$(cd backend && go env GOHOSTOS)" = linux || (echo "release requires a Linux build host"; exit 1)
	mkdir -p dist
	cd backend && GOPROXY=off GOFLAGS=-mod=mod CGO_ENABLED=1 GOOS=$(NATIVE_GOOS) GOARCH=$(NATIVE_GOARCH) go build -trimpath -ldflags="$(LDFLAGS)" -o ../dist/mcpanel-linux-$(NATIVE_GOARCH) ./cmd/mcpanel
	rm -f SHA256SUMS
	sha256sum dist/mcpanel-linux-$(NATIVE_GOARCH) > SHA256SUMS

# Cross-build only with an ARM64 C toolchain and ARM64 libsqlite3 development files.
CC_ARM64 ?= aarch64-linux-gnu-gcc
release-arm64: frontend
	mkdir -p dist
	cd backend && GOPROXY=off GOFLAGS=-mod=mod CGO_ENABLED=1 CC=$(CC_ARM64) GOOS=linux GOARCH=arm64 go build -trimpath -ldflags="$(LDFLAGS)" -o ../dist/mcpanel-linux-arm64 ./cmd/mcpanel
	rm -f SHA256SUMS
	sha256sum dist/mcpanel-linux-arm64 > SHA256SUMS
