#!/usr/bin/env bash
# Builds one archive per platform and their checksums:
#   scripts/release.sh VERSION DIST_DIR GOOS/GOARCH...
# internal/webui/assets must be up to date; `make release` rebuilds it first.
set -euo pipefail

version=${1:?version}
mkdir -p "${2:?destination}"
dist=$(cd "$2" && pwd)
shift 2
if [[ ! $version =~ ^[a-zA-Z0-9][a-zA-Z0-9._-]*$ || $# == 0 ]]; then
    echo 'Expected a version and at least one GOOS/GOARCH target' >&2
    exit 1
fi

# Unpacked by root, the files must belong to root and not to a user of the
# machine that built them. macOS adds extended attributes unless told not to.
export COPYFILE_DISABLE=1
if [[ $(tar --version) == *'GNU tar'* ]]; then
    pack=(tar --no-xattrs --owner=0 --group=0 --numeric-owner)
else
    pack=(tar --no-xattrs --uid 0 --gid 0 --numeric-owner)
fi

stage=$(mktemp -d "$dist/.release.XXXXXX")
trap 'rm -rf "$stage"' EXIT
cp README.md LICENSE "$stage/"
archives=()
for platform in "$@"; do
    os=${platform%/*}
    arch=${platform#*/}
    name="sql-mcp-$version-$os-$arch"
    exe=sql-mcp
    if [[ $os == windows ]]; then exe+=.exe; fi
    CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath \
        -ldflags="-s -w -X github.com/AgentSQLX/sqlx-mcp-server/internal/version.release=$version" \
        -o "$stage/$exe" ./cmd/sql-mcp
    if [[ $os == windows ]]; then
        archive="$name.zip"
        (cd "$stage" && zip -qX "$archive" "$exe" README.md LICENSE)
    else
        archive="$name.tar.gz"
        "${pack[@]}" -czf "$stage/$archive" -C "$stage" "$exe" README.md LICENSE
    fi
    archives+=("$archive")
    echo "$archive"
done

# The checksums cover this build alone, even if the destination holds older ones.
cd "$stage"
if command -v sha256sum >/dev/null; then
    sha256sum "${archives[@]}" >SHA256SUMS
else
    shasum -a 256 "${archives[@]}" >SHA256SUMS
fi
mv "${archives[@]}" SHA256SUMS "$dist/"
