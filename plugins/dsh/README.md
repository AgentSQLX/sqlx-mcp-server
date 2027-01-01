# SQLX MCP for DeepSeek Harness

In Desktop or Web, manage multiple SQL databases directly from the plugin page.
DSH starts a bundled Go helper over stdio. No separate HTTP service, SQLX
login or MCP token is needed. Use a database account with read-only access.

## Connect a database

1. Install the packaged **SQLX MCP** bundle (version 0.3.0 or later) on the
   DSH host and enable it. Open **Plugins → SQLX MCP → Settings**.
2. Select **Add instance**. Give it a name and notes, or leave the name
   blank to generate one. Choose a database type and enter the connection
   fields, or paste a connection string to populate them. Expand **Advanced
   parameters** for driver options such as TLS. SQLite defaults to memory.
   File mode opens an existing absolute path on the DSH host read-only.
3. **Test connection** runs a short database check without saving. **Save**
   stores the instance independently of the test. The first becomes the default.
4. Use the star to change the default. The other controls test a connection,
   browse tables and columns, edit the instance or delete it. Removing an
   instance leaves its database intact. Removing the default selects the
   first remaining instance.

The local helper provides `list_instances`, `list_objects`, `describe_object`
and `query`, all prefixed with `mcp__sqlx__`. Omit `instance` to use the
default, or pass an ID from `list_instances`. A misspelled ID fails.
The local helper omits `execute`. Use database permissions to restrict access.

**Storage and scope.** Instances are available to agents in this DSH profile.
Names and notes appear in tool results. Keep secrets out of them. The profile
patch holds a random reference to the catalog in DSH's credential store.
Protect the host's DSH home directory, including its credentials file. A
single connection from 0.2.0 appears as SQLX and migrates on the first edit.
Leave the password blank to retain saved credentials for the same target.
Re-enter credentials when changing hosts, users, drivers or connection
options. Delete all instances before uninstalling to clear their credential.

## Install

For the Web profile, install the release archive from a permanent location
with pnpm on PATH. For Desktop, use the app's plugin manager or quit the
app and use the CLI shipped with Desktop and `--profile desktop`.

```sh
dsh plugin --profile web add "$PWD/dsh-sqlx-mcp-0.3.0.tgz"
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
