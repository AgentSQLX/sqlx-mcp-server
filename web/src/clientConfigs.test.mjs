import test from "node:test";
import assert from "node:assert/strict";
import { connectionConfig } from "./mcpUrls.mjs";

test("Claude Desktop JSON uses stdio bridge and permits local HTTP", () => {
  const url = "http://127.0.0.1:8088/t/secret/mcp";
  const name = 'sql"\\\n中文';
  const config = JSON.parse(connectionConfig({ format: "claude-desktop", url, name }));
  assert.deepEqual(config.mcpServers[name], { command: "npx", args: ["-y", "mcp-remote", url, "--allow-http"] });
  const secure = JSON.parse(connectionConfig({ format: "claude-desktop", url: "https://db.example/mcp" }));
  assert.equal(secure.mcpServers.sql.args.includes("--allow-http"), false);
});

test("Codex TOML quotes names and URL, using stdio for SSE", () => {
  const name = 'sql"\\\n中文';
  const url = "https://db.example/t/token%22%5C/mcp";
  assert.equal(connectionConfig({ format: "codex", name, url }), `[mcp_servers.${JSON.stringify(name)}]\nurl = ${JSON.stringify(url)}\n`);
  const sse = connectionConfig({ format: "codex", transport: "sse", url: "http://127.0.0.1/sse" });
  assert.match(sse, /command = "npx"/);
  assert.deepEqual(JSON.parse(sse.match(/args = (.+)/)[1]), ["-y", "mcp-remote", "http://127.0.0.1/sse", "--allow-http", "--transport", "sse-only"]);
});

test("copy formats reject invalid URLs or unknown options", () => {
  assert.throws(() => connectionConfig({ url: "javascript:alert(1)" }), /HTTP/);
  assert.throws(() => connectionConfig({ url: "https://db.example", format: "other" }), /format/);
  assert.throws(() => connectionConfig({ url: "https://db.example", transport: "other" }), /transport/);
  assert.equal(connectionConfig({ url: "https://db.example" }), "https://db.example");
});
