# SQL MCP Server for DeepSeek Harness

This local [DSH bundle](https://github.com/deepseek-ai/deepseek-harness/blob/master/docs/user/develop/basic/publish.md)
connects a profile to a running SQL MCP Server through the built-in
`@deepseek-ai/dsh-mcp-client`. It uses Streamable HTTP and a Bearer token.
Install DSH and put `pnpm` on PATH for profile management. Tested with
DSH `0.3.0-rc.4`, pnpm `10.34.10` and Node.js 24.

## Install

1. Start `sql-mcp serve` separately. In its **Access tokens** page, create a
   dedicated token limited to the instances you need. Leave **Allow writes**
   disabled and use a read-only database account for read-only access.
   Disabling `execute` blocks that tool only. Keep the admin password and
   database connection strings on the server.
2. From the root of a **permanent checkout**, install into the profile you
   use. These commands use the Web profile. DSH links the bundle directory,
   so keep it in place.

   ```sh
   dsh plugin --profile web add "$PWD/plugins/dsh"
   dsh --profile web --dump-config
   ```

   Look for `id: mcp-sqlx`. This confirms configuration only. Avoid registering
   a second MCP server called `sqlx` in the same profile.
3. Set both variables in the environment of the DSH host, then start or
   restart the profile. For example, in Bash or Zsh, enter the token at the
   hidden prompt.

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
   addresses refer to the container itself. The bundle stays disabled if
   either variable is missing, the URL is invalid or the route is unsupported.
   Use a plain endpoint without user information, token paths, query strings
   or fragments.

   The bundle stores only a credential reference. DSH's local credential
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
a denied write and an out-of-scope query. It needs no model API key.

## Remove

```sh
dsh plugin --profile web remove dsh-sqlx-mcp
unset SQLX_MCP_URL SQLX_MCP_TOKEN
```

Revoke the dedicated token under **Access tokens** when retiring this connection.
