# OAuth for Streamable HTTP

OAuth grants are separate from copyable MCP keys. Each grant names a registered public client, the gateway or one fixed MCP resource, a nonempty set of approved instances and an optional `execute` permission. A browser session or `ADMIN_TOKEN` can approve a grant but neither is an MCP credential.

Only credential digests are stored in `tokens.sqlite`. The server issues an opaque access token for up to one hour. If offline access is requested and approved, each refresh replaces both tokens, with a fixed lifetime of 30 days from the initial exchange. Reuse of a spent refresh token revokes its grant. A device or app must sign in again after expiry or revocation. Deleting an instance removes its grant; recreating it does not restore access.

Use OAuth access tokens only in the `Authorization: Bearer` header of requests to the approved `/mcp` or `/db/ID/mcp` resource. They cannot be used in a link, a query string, a legacy SSE session or the management API. An approved grant permanently ends anonymous bootstrap, even if the grant is later revoked. Back up the data directory before upgrading; older versions cannot read the upgraded token store.
