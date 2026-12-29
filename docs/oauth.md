# OAuth sign-in and device codes

An MCP client that supports OAuth needs only the address of the server. The
client asks for access, an administrator approves it in the browser for chosen
instances, and the client keeps and renews its own credentials. No key has to be
copied into a configuration file. The [access tokens](../README.md#mcp-tokens)
created in the UI keep working beside it.

## Signing in

**Codex** needs this in `~/.codex/config.toml`, and nothing else:

```toml
[mcp_servers.sql-mcp]
url = "http://127.0.0.1:8088/mcp"
```

```bash
codex mcp login sql-mcp
```

`codex mcp add sql-mcp --url http://127.0.0.1:8088/mcp` does both. The browser
opens the approval page. Sign in with the admin password, choose the
instances and approve. Leave `bearer_token_env_var` out of this entry: a server
entry uses either a key or OAuth.

Access is read-only unless the client asks for more and the administrator turns
on **Allow writes**:

```bash
codex mcp login sql-mcp --scopes mcp:read,mcp:write,offline_access
```

Over SSH, `codex mcp login sql-mcp --no-browser` prints the address to open on
another computer. After the approval that browser cannot load the callback page:
copy its address and paste it into the terminal.

**Claude Code**:

```bash
claude mcp add --transport http sql-mcp http://127.0.0.1:8088/mcp
claude mcp login sql-mcp
```

**A device without a browser** signs in with a code
([RFC 8628](https://www.rfc-editor.org/rfc/rfc8628)). `mcp-remote` (needs Node.js)
does this for any MCP client that starts a command:

```bash
npx -y mcp-remote@0.19.1 https://mcp.example.com/mcp --transport http-only --device-code
```

It prints an address and a code. Open the address on your phone or computer,
enter the code and approve. The device needs no browser and no open port. Once
it is connected, stop it with Ctrl-C: the login is saved in `~/.mcp-auth`, and
the MCP client on that device starts the same command without asking again:

```json
{
  "mcpServers": {
    "sql": {
      "command": "npx",
      "args": ["-y", "mcp-remote@0.19.1", "https://mcp.example.com/mcp", "--transport", "http-only", "--device-code"]
    }
  }
}
```

Add `--allow-http` for an `http://` address. The first approval can also be given
from the UI: **Access tokens** → **Enter device code**.

Enter a code only from a device that you are setting up yourself. Whoever sends
you a code would get the access that you approve.

## When it is on

| `LISTEN` | `OAUTH_ISSUER` | OAuth |
| --- | --- | --- |
| loopback, the default of `serve` | not set | on, at `127.0.0.1` and `localhost` with that port |
| any | `https://mcp.example.com` | on, at that address |
| any | `http://localhost:8088` | on, for clients on the same machine, such as with a container |
| not loopback, such as `:8088` | not set | off: the server cannot know which of its names the clients use |
| any | `off` | off |

`OAUTH_ISSUER` (or `--oauth-issuer`) is the origin that clients use: `https://`,
or `http://` for loopback alone, without a path. The server never takes it from
a request or a proxy header.

While OAuth is on, the MCP routes always need a credential. **Upgrading:** a
server on loopback without any token used to accept anonymous MCP requests; it
now answers 401 until the client signs in or sends a key. Set `OAUTH_ISSUER=off`
to keep the anonymous start.

### Behind a proxy or in a container

Set `OAUTH_ISSUER` to the public address and forward the public `Host`, all paths
and the `Authorization` header. For nginx, add this line to the example in
[Reverse proxy](../README.md#reverse-proxy), or use `$http_host` when the port is
not 443:

```nginx
        proxy_set_header Host $host;
```

With a loopback `LISTEN`, the default, the host of the issuer needs no entry in
`ALLOWED_HOSTS`. With another one, such as `:8088`, name it there if a proxy on
the same machine connects over `127.0.0.1`, or the MCP routes answer
`403 invalid Host header` after the login. Administrators open the
approval page at the same address, so the UI has to be reachable there as well.

For a container used from its own host:

```bash
docker run -p 127.0.0.1:8088:8088 -e OAUTH_ISSUER=http://localhost:8088 …
```

## What an approval allows

- **One endpoint:** the gateway `/mcp`, or one `/db/ID/mcp`.
- **The chosen instances.** A fixed endpoint reaches its own instance only, and
  an instance added later is not included. Deleting an instance removes it from
  every grant; creating it again under the same ID does not bring it back. A
  grant without instances stops working.
- **Reading**, and `execute` if it was asked for and allowed. The privileges of
  the database account still apply.
- **A limited time.** Access tokens last an hour, and the client renews them for
  30 days from the login. After that it signs in again. A client that did not
  ask for `offline_access` signs in again after an hour.

**Access tokens** → **OAuth grants** lists the approvals, including one that its
device has not collected yet, so it can still be taken back. Revoking one takes
effect on the next tool call of that client alone, and does not reopen anonymous
access.

The credentials work only in the `Authorization: Bearer` header of the approved
endpoint: not in `/t/<token>/`, in `?token=`, on the legacy SSE routes or on the
management API. Renewing replaces both tokens. A refresh token that is used twice
revokes its grant, because a stolen copy looks the same, so do not copy a saved
login to another machine: sign in there.

## Clients

Clients register themselves (`POST /register`), which gives them an ID and no
access. Their names are not verified; the approval page says so.

- The callback must be `http://` on `127.0.0.1`, `localhost` or `[::1]`, on any
  port. Other callbacks a client offers are left out, and one that offers no
  loopback callback cannot sign in through the browser. Use a device code or a
  key there.
- PKCE with S256 and the `resource` parameter are required.
- Client ID metadata documents are not supported.

Tested with Codex 0.180.0, Claude Code 2.1.352 and `mcp-remote` 0.19.1.

## Endpoints

| Path | Purpose |
| --- | --- |
| `/.well-known/oauth-protected-resource/mcp`, `…/db/ID/mcp` | Metadata of an MCP endpoint (RFC 9728), which its 401 names |
| `/.well-known/oauth-authorization-server` | Metadata of the server (RFC 8414) |
| `POST /register` | Client registration (RFC 7591) |
| `GET /authorize` | Starts a login and opens `/oauth/consent` |
| `POST /device_authorization` | Starts a login with a code (RFC 8628) |
| `POST /token` | Exchanges a code, polls for a device, renews |
| `/oauth/consent`, `/device` | Approval pages of the UI |
| `POST /api/oauth/pending`, `POST /api/oauth/decision` | Used by the approval pages, with the admin credential |
| `GET /api/oauth/grants`, `DELETE /api/oauth/grants/{id}` | List and revoke, with the admin credential |

A request waits 10 minutes for an answer, and an authorization code is valid for
one minute. A restart of the server drops both; completed logins survive it.
Registrations and new logins are limited per client address, and behind a proxy
all clients share one, so limit at the proxy too where strangers can reach it.
Token requests are not limited: the secrets are too long to guess.

## Storage

`tokens.sqlite` holds digests of the credentials, never the credentials, next to
the registered clients and the grants. A registration lasts 90 days; one that an
administrator has approved is kept, because some clients never register again.
Grants belong to the issuer:
after a change of `OAUTH_ISSUER`, or of the port of a loopback listener, clients
sign in again. Earlier versions refuse to open the upgraded store, so back up the
data directory before an upgrade.

## If a login fails

| Message | Reason |
| --- | --- |
| `405 Method Not Allowed` on registration | The server is older than 1.0.0. Upgrade it, or use a key. |
| `OAuth is off on this server` | The listener is not loopback and `OAUTH_ISSUER` is not set. |
| `Use the address …`, or `Protected resource … does not match expected …` | The client uses another name for the server than `OAUTH_ISSUER`. |
| `invalid_redirect_uri` | The client offers no loopback callback. |
| `invalid_client` | The server does not know the client's saved registration, such as after an older data directory was restored. Delete the client's saved login, `~/.mcp-auth` for `mcp-remote`, and sign in again. |
| `Unknown or expired request` | The request is older than 10 minutes, was answered already, or the server was restarted. Start the login again. |
