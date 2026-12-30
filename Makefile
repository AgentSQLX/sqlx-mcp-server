PLATFORMS ?= linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64
# Names the archives and the binaries; without tags, the commit.
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
DIST_DIR ?= dist
.PHONY: all build frontend release test plugins test-plugins tidy clean help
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
plugins:
	mkdir -p "$(DIST_DIR)/plugins"
	npm pack ./plugins/dsh --ignore-scripts --pack-destination "$(DIST_DIR)/plugins"
	COPYFILE_DISABLE=1 tar -czf "$(DIST_DIR)/plugins/sqlx-mcp-orca.tar.gz" -C plugins orca/LICENSE orca/README.md orca/orca-plugin.json orca/icon.png orca/cover.png
test-plugins:
	mkdir -p dist
	CGO_ENABLED=0 go build -trimpath -o dist/sql-mcp ./cmd/sql-mcp
	npm install --prefix scripts/plugin-tests --ignore-scripts --no-save --no-package-lock --no-audit --no-fund \
		@deepseek-ai/dsh@0.3.0-rc.4 pnpm@10.34.10 @modelcontextprotocol/sdk@1.32.2
	PATH="$(CURDIR)/scripts/plugin-tests/node_modules/.bin:$$PATH" node plugins/dsh/test/smoke.mjs
	node scripts/plugin-tests/orca.mjs
tidy:
	go mod tidy
clean:
	rm -rf $(DIST_DIR)
help:
	@echo 'make build | release | test | plugins | test-plugins | clean (Go + Node required for building only)'
