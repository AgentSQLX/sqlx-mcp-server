PLATFORMS ?= linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64
# Names the archives and the binaries; without tags, the commit.
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
DIST_DIR ?= dist
.PHONY: all build frontend release test tidy clean help
all: build
frontend:
	cd web && npm ci --no-audit --no-fund && npm run build
build: frontend
	mkdir -p $(DIST_DIR)
	CGO_ENABLED=0 go build -trimpath -o $(DIST_DIR)/sql-mcp ./cmd/sql-mcp
release: frontend
	bash scripts/release.sh "$(VERSION)" "$(DIST_DIR)" $(PLATFORMS)
test: frontend
	cd web && npm test
	go test ./...
tidy:
	go mod tidy
clean:
	rm -rf $(DIST_DIR)
help:
	@echo 'make build | release | test | clean (Go + Node required for building only)'
