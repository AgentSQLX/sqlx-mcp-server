import test from "node:test";
import assert from "node:assert/strict";
import { connectionConfig } from "./mcpUrls.mjs";

const origin = "http://127.0.0.1:8088";
const tokens = [
  "sqlmcp_abc",
  "sp-" + "0az9".repeat(8),
  "sp-0054v5h7pgwk0ho3uvcz0nw8v",
];

for (const token of tokens) {
  test(`URL compatibility for ${token.length}-character tokens`, () => {
    for (const transport of ["mcp", "sse"]) {
      const options = { origin, token, transport };
      assert.equal(connectionConfig(options), `${origin}/t/${token}/${transport}`);
      for (const instance of ["app", "reporting"]) {
        assert.equal(
          connectionConfig({ ...options, instance }),
          `${origin}/t/${token}/db/${instance}/${transport}`,
        );
        for (const format of ["json", "toml"]) {
          const text = connectionConfig({ ...options, instance, format });
          assert.ok(text.includes(`${origin}/db/${instance}/${transport}`));
          assert.ok(!text.includes(token));
        }
      }
    }
  });
}

test("the origin may end with slashes", () => {
  assert.equal(
    connectionConfig({ origin: "https://sql.example.com:8443//", token: "t1" }),
    "https://sql.example.com:8443/t/t1/mcp",
  );
});

test("URL mode still escapes legacy tokens and instance IDs as path segments", () => {
  const options = { origin, token: "le/ga cy+%?#;token" };
  assert.equal(connectionConfig(options), "http://127.0.0.1:8088/t/le%2Fga%20cy%2B%25%3F%23%3Btoken/mcp");
  assert.equal(
    connectionConfig({ ...options, instance: "a/b c" }),
    "http://127.0.0.1:8088/t/le%2Fga%20cy%2B%25%3F%23%3Btoken/db/a%2Fb%20c/mcp",
  );
});

test("reject missing credentials, unsafe path segments and unknown transports", () => {
  for (const token of ["", ".", "..", "key\nvalue", "\ud800"]) {
    assert.throws(() => connectionConfig({ origin, token }), /token/i);
  }
  for (const instance of [".", "..", "\ud800"]) {
    assert.throws(() => connectionConfig({ origin, token: "t1", instance }), /instance/i);
  }
  assert.throws(() => connectionConfig({ origin: "", token: "t1" }), /origin/i);
  assert.throws(() => connectionConfig({ origin, token: "t1", transport: "ws" }), /transport/);
});
