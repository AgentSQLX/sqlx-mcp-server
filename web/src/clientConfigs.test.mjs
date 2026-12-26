import test from "node:test";
import assert from "node:assert/strict";
import { connectionConfig } from "./mcpUrls.mjs";

const origin = "https://db.example:8443";
const token = "sqlmcp_sample+key/with=", name = 'sql"\\\n中文';
const quoted = JSON.stringify(name);

for (const transport of ["mcp", "sse"]) {
  for (const instance of ["", "a/b c"]) {
    const options = { origin, token, transport, instance, name };
    const suffix = `${instance ? "/db/a%2Fb%20c" : ""}/${transport}`;
    const endpoint = origin + suffix;
    const target = `${transport} ${instance || "gateway"}`;

    test(`${target}: only URL mode puts the token in the path`, () => {
      assert.equal(connectionConfig(options), `${origin}/t/${encodeURIComponent(token)}${suffix}`);
      for (const format of ["json", "toml"]) {
        const config = connectionConfig({ ...options, format });
        assert.ok(config.includes(endpoint));
        assert.ok(!config.includes(token) && !config.includes(encodeURIComponent(token)));
        assert.doesNotMatch(config, /\/t\/|\?token=|--allow-http/);
      }
    });

    for (const includeToken of [false, true]) {
      const mode = includeToken ? "explicit inline token" : "environment";
      const args = [
        "-y", "mcp-remote@0.19.1", endpoint, "--no-oauth",
        "--transport", transport === "sse" ? "sse-only" : "http-only",
        "--header", "Authorization:${SQL_MCP_AUTH_HEADER}",
      ];
      test(`${target}: JSON bridge uses ${mode}, never a secret in argv`, () => {
        const config = connectionConfig({ ...options, format: "json", includeToken });
        const expected = { command: "npx", args };
        if (includeToken) expected.env = { SQL_MCP_AUTH_HEADER: `Bearer ${token}` };
        assert.deepEqual(JSON.parse(config), { mcpServers: { [name]: expected } });
      });

      test(`${target}: TOML uses ${mode} and only bridges legacy SSE`, () => {
        const config = connectionConfig({ ...options, format: "toml", includeToken });
        const header = `[mcp_servers.${quoted}]\n`;
        if (transport === "mcp") {
          const auth = includeToken
            ? `http_headers = { Authorization = "Bearer ${token}" }`
            : 'bearer_token_env_var = "SQL_MCP_AUTH_TOKEN"';
          assert.equal(config, `${header}url = "${endpoint}"\n${auth}\n`);
        } else {
          const auth = includeToken
            ? `env = { SQL_MCP_AUTH_HEADER = "Bearer ${token}" }`
            : 'env_vars = ["SQL_MCP_AUTH_HEADER"]';
          assert.equal(config, `${header}command = "npx"\nargs = ${JSON.stringify(args)}\n${auth}\n`);
        }
      });
    }
  }
}

test("only local bridge connections opt into plain HTTP", () => {
  for (const host of ["127.0.0.1", "localhost", "[::1]"]) {
    const origin = `http://${host}:8088`;
    for (const format of ["json", "toml"]) {
      const config = connectionConfig({ origin, format, transport: "sse", token });
      assert.match(config, /--allow-http/);
      assert.ok(config.includes(origin + "/sse"));
    }
  }
  for (const format of ["json", "toml"]) {
    for (const origin of ["http://remote.example", "http://localhost.example", "http://127.example"]) {
      assert.throws(() => connectionConfig({ origin, format, token }), /HTTPS/);
    }
  }
});

test("invalid header values cannot fall back to a token URL or enter a config", () => {
  for (const format of ["json", "toml"]) {
    for (const token of ["", "a b", "a\rb", "a\n", "a\0b", "a\tb", 'a"b', "${OTHER}", "a:other"]) {
      assert.throws(() => connectionConfig({ origin, format, token, includeToken: true }), /token/i);
    }
    assert.throws(() => connectionConfig({ origin, format, token, transport: "ws" }), /transport/);
  }
  assert.throws(() => connectionConfig({ origin, token, format: "yaml" }), /format/);
});

test("the config input is an origin, never an arbitrary URL with credentials", () => {
  for (const value of ["javascript:alert(1)", "https://user@db.example", `${origin}/t/key/mcp`, `${origin}?token=key`, `${origin}#key`]) {
    for (const format of ["url", "json", "toml"]) {
      assert.throws(() => connectionConfig({ origin: value, format, token }), /origin/i);
    }
  }
});
