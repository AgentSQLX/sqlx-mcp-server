# SQLX MCP for Orca

This declarative plugin registers one Streamable HTTP server called `sqlx`.
It has no worker, panel, extra host permissions or bundled database credentials.
It expects a **running SQL MCP Server** at `http://127.0.0.1:8088/mcp` on the
host running your agents. Use Orca 1.4.276 or later with plugin support.

## Install locally

1. Start the [server](https://github.com/AgentSQLX/sqlx-mcp-server#quick-start)
   with `sql-mcp serve --listen 127.0.0.1:8088 --data-dir ./data`.
   Open <http://127.0.0.1:8088/>, set the admin password and add a database.
   Use a read-only database account for read-only work. Leave OAuth enabled.
2. From the repository root, run the following on the Orca host.

   ```sh
   orca plugin validate ./plugins/orca --json
   orca plugin inspect ./plugins/orca --json
   orca plugin install "$PWD/plugins/orca" --json
   ```

   If Orca asks for approval, verify the folder, server name and URL. Run
   the install command Orca prints with the fingerprint for those exact files.
   You can also install the folder from **Settings → Plugins**.
3. Open **Settings → MCP servers → From plugins** on that host. Select the
   intended agents and workspaces before signing in. Check the default for
   future workspaces. They share this sign-in. Choose **Sign in**, approve
   only the instances needed and leave writes off.
4. Start a new session with a supported agent. Ask it to list the instances,
   then run `SELECT 42 AS answer` against one you approved. The gateway
   also provides `list_objects`, `describe_object` and `execute`. A tool can
   be listed even when the server denies its use.

`orca mcp list --json` shows the server with plugin key `local.sqlx-mcp` for
a folder install. If `sqlx` was taken, use the assigned name. For standalone
DeepSeek Harness, install the [DSH bundle](https://github.com/AgentSQLX/sqlx-mcp-server/tree/main/plugins/dsh)
in the desired profile. Avoid registering the same endpoint twice in one agent.

## Other hosts and ports

- The address belongs to the manifest. For another deployment, copy this
  folder, edit only `contributes.mcpServers[0].url` and validate the copy.
  Use an HTTPS address ending in `/mcp` or `/db/INSTANCE_ID/mcp` off loopback.
  Set [OAUTH_ISSUER](https://github.com/AgentSQLX/sqlx-mcp-server/blob/main/docs/oauth.md)
  to the origin that both the agent host and the approving browser can reach.
  Match the hostname exactly, including `localhost` versus `127.0.0.1`.
  The fixed-instance endpoint omits `list_instances` and the `instance` argument.
- On a remote host, loopback points to that host or container. If the runtime
  reports “Plugin service is not available”, or you need to set a private
  Authorization header, use **Settings → MCP servers → Custom server** on that
  host. Enter the URL and sign in, or set `Authorization` to `Bearer <MCP token>`
  in the connection details. Never embed a secret, token path or headers in
  the plugin. The manifest is public.
- If sign-in is missing, check `/healthz`, the issuer and whether the service
  was running when the plugin was enabled. Disable and re-enable the plugin
  after correcting the address or starting the service.

## Remove

For a folder install run `orca plugin uninstall local.sqlx-mcp --json`.
Revoke the grant on the SQL MCP Server **Access tokens** page to end server
access. Removing the plugin leaves the server and its databases running.
