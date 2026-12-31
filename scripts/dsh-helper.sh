#!/usr/bin/env bash
set -euo pipefail
out=${1:?output directory}
shift
version=$(node -p "require('./plugins/dsh/package.json').version")
mkdir -p "$out"
for target in "$@"; do
  os=${target%/*}
  arch=${target#*/}
  name="sql-mcp-dsh-$os-$arch"
  if [[ "$os" == windows ]]; then name+=.exe; fi
  CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -trimpath -buildvcs=false \
    -ldflags="-s -w -X github.com/AgentSQLX/sqlx-mcp-server/internal/version.release=v$version" -o "$out/$name" ./cmd/sql-mcp-dsh
done
