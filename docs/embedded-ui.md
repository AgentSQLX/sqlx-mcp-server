# Embedded management UI

Build with `cd web && npm ci && npm run build`, then build the Go binary. Assets are committed in internal/webui/assets so ordinary Go builds also work. CI rebuilds the bundle with Node 24 and fails when the committed assets differ, so commit the rebuilt assets with every change under `web/`. Node is only needed to build and test the UI, not to run the server. Mount webui.Handler() at `/`; mount management `/api/` handlers separately first. UI navigation supports `/instances` and `/tokens` without runtime CDN access.

The instance and token pages load through React lazy imports. Vite 8's
`build.rolldownOptions.output.codeSplitting` separates React and Ant Design
dependencies from application code; lower-level UI dependencies stay in a
separate vendor chunk, keeping the normal chunk warning threshold. Commit every emitted JS and
CSS file: `//go:embed assets/*` includes nested chunk files recursively. Build
the frontend before compiling Go so the binary contains matching entry files
and dynamic imports. Hashed assets use immutable caching; HTML is revalidated.
The Go tests check the embedded asset bytes and references. The browser audit
also supports the compiled Go server and checks route chunks load on demand,
including direct navigation to `/tokens`, with no failed static asset requests.

The interface manages instances, connection tests, defaults, metadata browsing, token creation, permission editing and revocation. **Edit** shows a saved connection without its secrets, and a secret left blank keeps its saved value (see [Connection form](#connection-form)). MCP token secrets are fetched only when copying; they are not persisted by the frontend. The admin credential is different; it is described under [Signing in](#signing-in). SQL execution and row previews are intentionally absent. Metadata naming groups can be expanded and pages followed.

`/oauth/consent` and `/device` approve MCP clients that sign in with [OAuth](oauth.md). They stand alone: they share the admin session but load neither the lists nor their actions. An approval is sent once. If the session has ended, the page asks for a sign-in and then shows the request again, with nothing chosen, instead of repeating the approval. A device code is never taken from the address, and the browser goes only to the callback that the request named.

Module browser acceptance uses mocked API responses with actual embedded assets. Full application acceptance must mount the real instance, metadata and token APIs. A session (or the `ADMIN_TOKEN`) remains required on every `/api` call except the three sign-in routes; the backend has no rule about `Origin`.

## Signing in

A server that has neither an `ADMIN_TOKEN` nor an admin password lets whoever opens the page first choose the password: the dialog asks for it twice, 10 to 256 characters, kept exactly as typed (blanks included, nothing normalized). The server keeps only an argon2id hash of it. Every later visit asks for that password. A server that has only an `ADMIN_TOKEN` asks for the token instead, and offers no way to change a password. An expired session opens the same sign-in form, without an extra explanation. While the form is being determined the dialog shows `Checking…`; if the check fails, it shows one error with a retry button instead of guessing a form. The server's side, including the limits, is described in the README under [Admin password](../README.md#admin-password).

`web/src/adminSession.mjs` does the exchange and `web/src/AdminDialogs.jsx` draws the dialogs. What the browser keeps is the session that signing in gives (`sqlsess_…`, valid for 24 hours and ended by a restart of the server, a change of password or **Sign out**), never the password. `web/src/adminApi.mjs` sends the session as a Bearer header on every `/api` call. When the API answers 401 it asks for a sign-in: one dialog for all requests that fail together, then each is retried once with the new session. A session that is refused as soon as it was issued is reported rather than asked for again, so a fault of the server cannot become a dialog that returns for ever. The session is kept in local storage until **Sign out**, or in memory until the page closes when storage refuses the write. An `ADMIN_TOKEN` kept by an earlier version of the page, or typed as the password, works in its place; any other token kept by an earlier version is refused once and replaced by the sign-in.

The password travels only in the JSON body of the sign-in request. It is never trimmed, never put in a URL or a header, and the page does not keep it. **Sign out** forgets the session at once, drops the replies to requests still in flight (so nothing loaded with it comes back on screen) and tells the server to end it; the notice to the server is a courtesy, and a failure of it changes nothing. After wrong passwords the server makes the form wait: the dialog shows the seconds left, keeps what was typed and does not retry by itself, which would only renew the wait.

**Change password** (an icon in the header, shown only when there is a password to change) asks for the current password and the new one twice. The server ends every other session and sends a new one for this page, which carries on with it. A 401 that arrives while the change is under way waits for the new session instead of asking for a sign-in.

## Icons

The controls that do something are icons without words: navigation, add, save, confirm, test connection, set default, browse, edit, delete and revoke, next page, sign in, change password and sign out. Each keeps the name it had as text, as its accessible name (`aria-label`), and shows it as a tooltip while the pointer is over it and while it has focus from the keyboard. `web/src/IconButton.jsx` refuses a button without a label, so no icon is nameless. The icons come from `@ant-design/icons`, are bundled with the UI and need no CDN, and live in `web/src/icons.jsx`, which hides them from assistive technology: the control carries the name.

Whose focus it is, the browser decides (`:focus-visible`): Tab shows the tooltip and a click does not. A dialog that hands the focus back to the button that opened it leaves no tooltip behind when it was closed with the mouse, and shows it when it was closed with the keyboard, because that focus is the keyboard's. A browser that does not know `:focus-visible` counts every focus as the keyboard's, so that a keyboard user still gets the name; there a click leaves the tooltip showing until the focus moves on. Escape hides the tooltip without moving the pointer or the focus (WCAG 1.4.13). The tooltip hears the key before the page does, so it goes even when an open list or dialog takes the key for itself, and a dialog still gets the key. The tooltip stays hidden until what showed it, the pointer or the focus, has left the button and come back; the other of the two shows it again as soon as it arrives. A disabled button has its tooltip too. Browsers differ in which events they deliver to a disabled button, and React withholds some of its mouse events from one (`mouseenter` among them), so the button sits in a `span` that listens in its place; `.icon-button-disabled` in `web/src/style.css` lets the pointer through the button to that `span`.

The **Instances** heading and add button share a row. Cards fill the available width and show the name (ID only if unnamed), database type, address, database or SQLite path, user and nonempty notes. IPv6 addresses use brackets. Cards use the list response, not a separate `/connection` request per instance. The summary excludes passwords, raw DSNs and detailed connection parameters.

Cards show explicit ports and omit uncertain defaults, including for CockroachDB, ClickHouse and named SQL Server instances. For PostgreSQL-family URLs, unambiguous `host`, `port`, `user` and `dbname` (or `database`) options can supply missing fields. A conflicting field is omitted rather than guessing which value wins. Cards do not copy server environment variables or service file contents. SQL Server's database comes from a single `database` query parameter (case-insensitive), not the instance path. Duplicate database parameters leave the field blank.

Connection state occupies a fixed slot after the five action buttons. Touch screens use a 4px gap between 44px buttons so the icon stays on the row at the grid's 320px target card width. Only the instance being tested has its test button disabled. The result never moves the controls. Hover, Tab or tap the result icon for the status, duration or error. Escape dismisses the tooltip without moving focus. On touch screens, testing leaves no button label over the card; tap outside to dismiss the result details. The icon also names the live status region.

The status icons differ in shape as well as colour. Each icon colour keeps at least 3:1 against white, against `#fafafa` (antd's hovered table row) and against the page background `#f4f6fa` (WCAG 1.4.11): `web/src/iconColors.test.mjs` reads the colours from `web/src/style.css`, so `npm test`, and with it CI, fails on a fainter one. The page you are on in the header is marked by a bar under its icon, and by a thicker bottom border where the browser forces its own colours (`forced-colors`) and drops shadows, not by colour alone. `data-testid`, `data-status` and `data-default` do not depend on the icons. `web/tests/icons.spec.mjs` checks the names, the tooltips (shown by hovering and by Tab, hidden by leaving and by Escape, not left showing by a click or by a dialog closing, and kept for disabled buttons), the marker of the current page and that no button is nameless.

## Schema browsing

Selecting a table or view clears the previous details immediately and shows
`Loading metadata…`. The result or a safe error is displayed in the schema
panel. Switching objects, instances or pages discards stale replies, including
stale failures. Table groups still expand through their `group_id` rather than
being described as real tables.

PostgreSQL structure is read from the normal system catalogs using the configured
role. Reading metadata does not require permission to select the table's data.
The browser quotes schema and object identifiers containing literal dots or
quotes, so a listed name identifies that same object when its details are read.

## Connection form

Choose a database type to use its default port, then enter host, credentials and database. SQLite offers a server file path or ephemeral memory database. Pasting a URL-style DSN populates the fields; extra query parameters are retained. Fields and the plaintext DSN stay synchronized automatically; there is no separate generation step. Credentials and database path components are percent-encoded. Blank instance names receive type/user/port/random suffix, or SQLite filename/suffix. The form generates an internal ID automatically and does not expose an ID field.

**Edit** loads the saved connection from `GET /api/instances/{id}/connection`. The server removes the password and nonempty [credential parameters](command-modes.md#secret-handling) before sending the DSN. The password field starts empty and asks the browser not to autofill it (`autocomplete="new-password"`). A note indicates whether the server kept credentials out of the form. If you navigate away or open another dialog before the connection loads, the page ignores the previous Edit reply, including any error.

- **Change only the name or notes:** the UI sends no DSN. The stored connection stays byte-for-byte unchanged.
- **Change the connection:** the UI sends the edited DSN with `keep_secrets: true`. A blank password keeps the saved password, even for a different host. Typing a new password replaces it. Only the password in the URL's user information carries across network driver families; credential parameters stay within the same driver. SQLite inherits no credentials.
- **SQL Server:** the form reads the `database` parameter case-insensitively, so an existing `Database` value stays in the Database field rather than becoming a duplicate parameter.
- **Remove a password:** send a complete DSN to `PATCH /api/instances/{id}` without `keep_secrets`. The UI has no clear-password control. See [Editing a saved connection](management-ui.md#editing-a-saved-connection) for the API rules.

Some saved connections cannot be edited here in full:

- If the server cannot display the DSN safely (for example, a network DSN with `#` or a `;` in its query), the dialog shows a notice instead. You can still edit the name and notes. Replace the connection through the API.
- If the form cannot parse the redacted DSN, it shows the text and a validation error. You can still save the name and notes without changing the DSN.
- Editing a structured field can add a default port to a DSN that omitted it. For CockroachDB, the form uses 26257 but lib/pq defaults to 5432. For a SQL Server named instance, an explicit 1433 replaces port discovery through SQL Server Browser.

Unit tests: `cd web && npm test` runs every `src/*.test.mjs` with the Node test runner, in CI as well.

Browser contracts (`web/tests/*.spec.mjs`, Playwright, not part of CI): set `BASE_URL` to an isolated embedded UI and use `--workers=1`. `admin-password` and `instance-cards` mock `/api`; the latter checks the full action row across pending, repeated success and long failures at 360, 768 and 1440px with mouse and touch. The real-backend cases in `connection`, `tokens` and `icons` need the test server's `ADMIN_TOKEN`. The PostgreSQL case also needs an instance named by ID `meta`, connected as `usage_only` to a disposable database prepared with `cmd/sql-mcp/testdata/postgres_metadata.sql`. Use a fresh data directory, not a running installation.

Connection fields now update the plaintext DSN immediately; edits to the DSN reverse-fill fields. Partial invalid text stays visible and disables save/test until corrected. Common parameter tags are mutually exclusive per key; “default” removes that key, retaining unrelated parameters. Parameters use `&` between `key=value` pairs and percent encoding within values, not spaces or commas as separators. Suggested usernames/database names are editable common suggestions, never a promise about server configuration; passwords are never suggested.

**Test connection** uses the saved instance (`POST /api/instances/{id}/test`) until the connection changes. Only this test records status. A new connection uses `POST /api/connection/test`; an edited connection uses `POST /api/instances/{id}/connection/test` with the same credential rules as Save. Both draft tests redact passwords and recognized credential values from driver errors without saving the draft. The form clears results when the connection changes, ignores stale replies and allows a valid configuration to be saved even after a failed test.
