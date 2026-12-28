# Releasing

A release is a tag `vMAJOR.MINOR.PATCH`, six archives with their checksums on
GitHub, and a container image in the GitHub Container Registry (GHCR). Nothing is
pushed to Docker Hub.

## Archives

From a clean checkout of the commit to release, with Go 1.26+, Node 24, Bash,
`tar` and `zip`:

```bash
GOTOOLCHAIN=go1.26.12 make release VERSION=v1.0.0
(cd dist && shasum -a 256 -c SHA256SUMS)
```

Build with the Go release line that `go.mod` names, as CI and the image do, at its
latest patch. A newer line can raise the oldest system that the binaries run on:
Go 1.26 builds for macOS 12 and later, Go 1.27 for macOS 13 and later.

This rebuilds the UI and writes one archive for Linux, macOS (`darwin`) and Windows on
`amd64` and `arm64`, built without CGO, plus `SHA256SUMS`. Each holds `sql-mcp`
(`sql-mcp.exe`), `README.md` and `LICENSE`. `VERSION` is what `sql-mcp version` and
the MCP handshake report; without it the name comes from `git describe`. A subset:

```bash
make release VERSION=v1.0.0 DIST_DIR=/tmp/trial PLATFORMS="linux/arm64 windows/amd64"
```

## Publishing

1. Wait for CI on the merge commit in `main`, and build the archives from exactly
   that commit.
2. Create a draft with the archives and `SHA256SUMS`, and check it:

   ```bash
   gh release create v1.0.0 --draft --target <commit> --title v1.0.0 \
     --notes-file notes.md dist/sql-mcp-v1.0.0-* dist/SHA256SUMS
   ```

3. Publish the draft. This creates the tag, and the `Docker` workflow builds the
   tagged commit and pushes `ghcr.io/longkeyy/sqlx-mcp-server:v1.0.0` for
   `linux/amd64` and `linux/arm64`.

The workflow uses the token of its own run, so there is no secret to set up. It
checks the pushed image, and moves `latest` only if the release is the newest
stable one. Prereleases and other tag names get no image. Pull requests build the
image for both platforms and push nothing.

If the workflow fails after a release, fix it on `main` and run it again for that
tag: **Actions → Docker → Run workflow**, or

```bash
gh workflow run docker.yml -f tag=v1.0.0
```

Do not move or reuse a published tag. Release a new patch version instead.

## First image

GitHub makes a new container package private, even in a public repository. Once
the first image is there, open the package **sqlx-mcp-server** from the profile's
**Packages** tab, then **Package settings → Change visibility → Public**. There is
no API for this, and a public package cannot be made private again. Then check
that anyone can pull it:

```bash
DOCKER_CONFIG="$(mktemp -d)" docker pull ghcr.io/longkeyy/sqlx-mcp-server:v1.0.0
```
