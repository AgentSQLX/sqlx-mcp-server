# Releasing

Each release has a `vMAJOR.MINOR.PATCH` tag, six server archives, two plugin
archives and a shared `SHA256SUMS` on GitHub. The Docker workflow publishes
the container image to GitHub Container Registry (GHCR).

Starting with `v1.1.0`, publish releases from
[AgentSQLX/sqlx-mcp-server](https://github.com/AgentSQLX/sqlx-mcp-server)
and images to `ghcr.io/agentsqlx/sqlx-mcp-server`. Preserve all published Git
tags and leave the images and tags at `ghcr.io/longkeyy/sqlx-mcp-server`
unchanged.

## Archives

From a clean checkout of the commit to release, with Go 1.26+, Node 24, Bash,
`tar` and `zip`:

```bash
(
  set -e
  GOTOOLCHAIN=go1.26.12 make release VERSION=v1.1.0
  make plugins
  cd dist
  dsh="dsh-sqlx-mcp-$(node -p "require('../plugins/dsh/package.json').version").tgz"
  cp "plugins/$dsh" plugins/sqlx-mcp-orca.tar.gz .
  shasum -a 256 "$dsh" sqlx-mcp-orca.tar.gz >> SHA256SUMS
  shasum -a 256 -c SHA256SUMS
)
```

Build with the Go release line that `go.mod` names, as CI and the image do, at its
latest patch. A newer line can raise the oldest system that the binaries run on:
Go 1.26 builds for macOS 12 and later, Go 1.27 for macOS 13 and later.

`make release` rebuilds the UI and produces a server archive for Linux,
macOS (`darwin`) and Windows on each of `amd64` and `arm64`, built without CGO.
Each contains `sql-mcp` (`sql-mcp.exe` on Windows), `README.md` and `LICENSE`.
`VERSION` sets the version reported by `sql-mcp version` and the MCP handshake.
It defaults to the output of `git describe`.

`make release` replaces `SHA256SUMS`. Always append the plugin checksums
afterwards. Use the filenames that users download, without the `plugins/`
prefix. Verify that all eight archives pass.

To build a subset of the server archives for a trial, use a separate directory.

```bash
make release VERSION=v1.1.0 DIST_DIR=/tmp/trial PLATFORMS="linux/arm64 windows/amd64"
```

## DSH plugin builds

`make plugins` compiles the private stdio helper for each target in
`PLATFORMS` and stages the npm bundle in a clean directory. For publication,
use the full default platform list and publish the resulting tarball.
A raw Git subdirectory or `npm publish` in `plugins/dsh` lacks the release
helpers. For the DSH Discover index, use the published npm version as the
install source. Keep the previous Git versions for existing clients.

## Publishing a standalone DSH version

After CI passes on main, build with `make plugins` at that commit. Create a
GitHub Release named `dsh-sqlx-mcp@MAJOR.MINOR.PATCH` with the plugin version
from `plugins/dsh/package.json`. Attach the complete npm tarball and a
`SHA256SUMS` file generated from its directory. Use a draft until both assets
are uploaded. Leave the server release marked as the latest GitHub release.

Publishing the stable release triggers [Publish DSH to npm](../.github/workflows/publish-dsh.yml).
It validates the tag and bundle and tests the downloaded archive. Only the
second job can publish. It checks the digest again, publishes the same archive
and verifies the npm integrity value. An existing version must match exactly.
After npm serves the version, update the
[DSH Discover index](https://github.com/AgentSQLX/dsh-index) with the npm
publication time and test a fresh install.

Configure [npm trusted publishing](https://docs.npmjs.com/trusted-publishers/)
once for this package. Limit the GitHub environment `npm-dsh` to branch
`main` and tags `dsh-sqlx-mcp@*`. In npm select GitHub Actions, allow
direct publishing and use these exact settings, or run as a maintainer:

```bash
npm trust github dsh-sqlx-mcp --repo=AgentSQLX/sqlx-mcp-server \
  --file=publish-dsh.yml --environment=npm-dsh --allow-publish
```

No npm access token is needed in GitHub. To test an existing release without
publishing, run the following from main. For a failed publication, first check
the registry and retry with `-f dry_run=false`. A version previously staged on
npm must be approved separately in account settings under Staged Packages.

```bash
gh workflow run publish-dsh.yml --ref main -f tag=dsh-sqlx-mcp@0.4.0 -f dry_run=true
```

## Publishing a server release

1. Wait for CI on the merge commit in `main`, and build the archives from exactly
   that commit.
2. Create a draft with the archives and `SHA256SUMS`, and check it:

   ```bash
   gh release create v1.1.0 --draft --target "$(git rev-parse HEAD)" --title v1.1.0 \
     --notes-file notes.md dist/sql-mcp-v1.1.0-* \
     "dist/dsh-sqlx-mcp-$(node -p "require('./plugins/dsh/package.json').version").tgz" dist/sqlx-mcp-orca.tar.gz dist/SHA256SUMS
   ```

3. Publish the draft. This creates the tag, and the `Docker` workflow builds the
   tagged commit and pushes `ghcr.io/agentsqlx/sqlx-mcp-server:v1.1.0` for
   `linux/amd64` and `linux/arm64`.

The workflow uses the token of its own run, so there is no secret to set up. It
checks the pushed image, and moves `latest` only if the release is the newest
stable one. Prereleases and other tag names get no image. Pull requests build the
image for both platforms and push nothing.

If the workflow fails after a release, fix it on `main` and run it again for that
tag: **Actions → Docker → Run workflow**, or

```bash
gh workflow run docker.yml -f tag=v1.1.0
```

Do not move or reuse a published tag. Release a new patch version instead.

## First image

GitHub makes a new container package private, even in a public repository. Once
the first image is there, open the package **sqlx-mcp-server** from the
**AgentSQLX → Packages** tab. Choose **Package settings → Change visibility →
Public**. A public package cannot be made private again. Check that anyone
can pull the image with an empty Docker configuration.

```bash
DOCKER_CONFIG="$(mktemp -d)" docker pull ghcr.io/agentsqlx/sqlx-mcp-server:v1.1.0
```
