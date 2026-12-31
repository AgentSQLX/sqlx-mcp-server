# SQLX MCP for DeepSeek Harness

In Desktop or Web, configure one SQL database directly from the plugin page.
DSH starts a bundled Go helper over stdio. No separate HTTP service, SQLX
login or MCP token is needed. Use a database account with read-only access.

## Connect a database

1. Install the packaged **SQLX MCP** bundle (version 0.2.0 or later) on the
   DSH host and enable it. Open **Plugins → SQLX MCP → Settings**.
2. Choose PostgreSQL, MySQL, SQLite, SQL Server or ClickHouse. Enter the
   database name, host, port and database credentials as applicable. Choose
   **Connection string (DSN)** for a [supported database URL](https://github.com/AgentSQLX/sqlx-mcp-server#configuration)
   with driver options such as TLS. For SQLite, use an absolute file path on
   the DSH host. Existing files open read-only. Use `:memory:` to try a
   temporary database without a file.
3. Choose **Save and connect**. Once connected, select **Test connection**
   or ask the agent to run `SELECT 42 AS answer`. A test opens a separate
   connection and checks which tools the server advertises.

The local tools are `mcp__sqlx__list_objects`, `mcp__sqlx__describe_object`
and `mcp__sqlx__query`. The local helper omits `execute`. Use database
permissions to restrict accessible data and prevent writes.

**Storage and scope.** The connection belongs to the DSH profile and is
available to its agents, including after a restart. The complete connection
string goes into DSH's credential store. The profile patch contains a random
reference. Protect the DSH home directory, including its credentials file.
The form never reads a saved password back. **Replace connection** requires
fresh details and replaces the saved credential when you save. **Disconnect**
removes the reference and credential. Disconnect before uninstalling if you
want to clear them.

## Install

For the Web profile, install the release archive from a permanent location
with pnpm on PATH. For Desktop, use the app's plugin manager or quit the
app and use the CLI shipped with Desktop and `--profile desktop`.

```sh
dsh plugin --profile web add "$PWD/dsh-sqlx-mcp-0.2.0.tgz"
```

The default archive includes Linux, macOS and Windows helpers for amd64
and arm64. A Git checkout alone lacks the compiled helper. For development,
run these commands at the root of the SQL MCP Server repository and keep
the checkout in place.

```sh
make dsh-helper
dsh plugin --profile web add "$PWD/plugins/dsh"
```

For Discover, add the following source under **Plugins → Discover** with
**Custom plugin indexes** enabled. Check the version and install source
before installing. Older 0.1.x releases only connect to a running HTTP server.

```text
https://raw.githubusercontent.com/AgentSQLX/dsh-index/main/index.json
```

## Existing server connections

To keep the previous OAuth workflow, set `SQLX_MCP_URL` explicitly, even
for `http://127.0.0.1:8088/mcp`, before starting Desktop or Web. Choose
**Connect SQLX MCP** and approve the required instances in the browser.
For token access, set both `SQLX_MCP_URL` and `SQLX_MCP_TOKEN` in the host
environment. This also works in a headless base profile. Use a limited
token with writes disabled. The DSH credential provider can override the
token with a managed credential of the same name.

Use an HTTPS URL ending in `/mcp` or `/db/INSTANCE_ID/mcp`. HTTP is allowed
only for loopback. Keep credentials, query strings and fragments out of
the URL. A token alone never selects a host. Environment configuration
takes precedence over the direct connection. Unset both variables and
restart DSH to return to the local database form.

## Verify or remove

`make test-plugins` runs isolated SQLite, OAuth and token checks without
a model API key. To test a specific archive set `SQLX_TEST_PACKAGE` to its
absolute path. Tested with Node 24, pnpm 10.34.10 and DSH 0.3.0-rc.4 and
0.4.0-rc.2.

```sh
dsh plugin --profile web remove dsh-sqlx-mcp
```

Revoke any remote tokens or grants separately in SQL MCP Server.
