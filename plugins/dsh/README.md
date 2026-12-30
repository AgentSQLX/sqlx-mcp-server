# SQLX MCP for DeepSeek Harness

Connect DeepSeek Harness (DSH) to a running [SQL MCP Server](https://github.com/AgentSQLX/sqlx-mcp-server#quick-start)
to browse schemas and query databases. On Desktop and Web, the plugin page
can authorize access using OAuth. A dedicated Bearer token also works for
headless profiles. Both use Streamable HTTP.

Install DSH and put `pnpm` on PATH for profile management. Tested with DSH
`0.3.0-rc.4` and `0.4.0-rc.2`, pnpm `10.34.10` and Node.js 24.

## Install

Choose one method for the profile you use. The examples use the Web profile.

### From a checkout

Run this command at the repository root. DSH links the bundle directory, so
keep the checkout in place.

```sh
dsh plugin --profile web add "$PWD/plugins/dsh"
```

### From Discover or npm

On Desktop use Discover in the app. If upgrading from 0.1.1, update the
bundle to 0.1.2 or later, then enable it again.

1. In **Plugins → Experimental plugins**, enable **Custom plugin indexes**.
2. Open **Discover → Add index source** and paste the AgentSQLX index URL.

   ```text
   https://raw.githubusercontent.com/AgentSQLX/dsh-index/main/index.json
   ```

3. Find **SQLX MCP** by **AgentSQLX**. Select **Install**, check the source
   and version for `dsh-sqlx-mcp`, then confirm.

To install in the Web profile from npm, run this command instead.

```sh
dsh plugin --profile web add dsh-sqlx-mcp@0.1.2
```

## Connect

### Desktop and Web with OAuth

1. Start `sql-mcp serve` separately. Open <http://127.0.0.1:8088/> to set
   the admin password and add a database. Use a read-only database account.
2. With both environment variables unset, enable **SQLX MCP** under **Plugins**.
   Select **Connect SQLX MCP** on its page. DSH waits for your approval
   before connecting to `http://127.0.0.1:8088/mcp`.
3. In the browser on the DSH host, approve only the databases you need.
   Return to DSH to check the connection. The plugin requests read access
   and offline renewal. You can sign out on the same plugin page. Revoke
   the grant in SQL MCP Server to end access on the server as well.

For another endpoint, set only `SQLX_MCP_URL` and restart DSH. The address
must be reachable by DSH and the approving browser. See the server's
[OAuth guide](https://github.com/AgentSQLX/sqlx-mcp-server/blob/main/docs/oauth.md).
The account button requires a profile with DSH's MCP manager and connector
accounts. In a base profile use the token method below.

### Bearer token

Start `sql-mcp serve` separately. In **Access tokens**, create a dedicated
token limited to the instances you need. Leave **Allow writes** disabled
and use a read-only database account for read-only access. Disabling
`execute` blocks that tool only. Keep the admin password and database
connection strings on the server.

Run `dsh --profile web --dump-config` and look for `id: mcp-sqlx`. This
confirms configuration only. Avoid registering a second MCP server called
`sqlx` in the same profile.

Set both variables in the DSH host environment and restart the profile.
In Bash or Zsh, enter the token at the hidden prompt.

```sh
export SQLX_MCP_URL=http://127.0.0.1:8088/mcp
printf 'SQL MCP token: '
IFS= read -rs SQLX_MCP_TOKEN
printf '\n'
export SQLX_MCP_TOKEN
dsh --profile web
```

Use a trusted HTTPS endpoint for a remote server. HTTP is accepted for
`127.0.0.1`, `localhost` and `[::1]` on the DSH host. In a container these
addresses refer to the container itself. If the URL is invalid or a token is supplied without an endpoint, the
plugin skips registration. It never sends a token to a fallback address.
Use a plain endpoint without user information, token paths, query strings
or fragments.

In token mode the bundle stores only a credential reference. DSH's local credential
provider prefers an existing managed credential named `SQLX_MCP_TOKEN`
over the launch environment. Check for a stale entry if access differs
from what you expect. Keep tokens out of source files and prompts.

## Verify

For `/mcp`, ask DSH to call `mcp__sqlx__list_instances`, then run
`SELECT 42 AS answer` using `mcp__sqlx__query` on an authorized instance.
For `/db/reports/mcp`, omit the `instance` argument and call the query tool
directly. Both routes also expose `list_objects`, `describe_object` and
`execute` under the same prefix. The server enforces token permissions on
each call, even when a tool is visible.

For an automated check from the repository root, put `node` (24), `dsh`
and `pnpm` (tested with 10.34.10) on PATH and run the following on macOS or Linux.

```sh
make build
node plugins/dsh/test/smoke.mjs
```

The check creates a temporary DSH home and a loopback SQLite server. It
installs the bundle and invokes the registered tools on both routes, including
a denied write and an out-of-scope query. It also tests manual enablement,
OAuth approval and sign-out in a disposable Web profile. It needs no model API key.

## Remove

```sh
dsh plugin --profile web remove dsh-sqlx-mcp
unset SQLX_MCP_URL SQLX_MCP_TOKEN
```

Revoke the dedicated token under **Access tokens** when retiring this connection.
