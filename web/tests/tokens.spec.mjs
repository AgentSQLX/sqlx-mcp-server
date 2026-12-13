import { test, expect } from "@playwright/test";
import { mkdtempSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { TOKEN_KEY } from "../src/adminApi.mjs";

const initialize = {
  jsonrpc: "2.0",
  id: 1,
  method: "initialize",
  params: {
    protocolVersion: "2025-03-26",
    capabilities: {},
    clientInfo: { name: "ui-test", version: "0" },
  },
};
const mcpHeaders = {
  Accept: "application/json, text/event-stream",
  "Content-Type": "application/json",
};
const secret = "sp-0054v5h7pgwk0ho3uvcz0nw8v";

// mockApi answers /api as the server would, with the given instances and
// tokens, and returns the bodies of the tokens created. A created token
// reaches the instances its request names, or every instance.
async function mockApi(page, { instances, tokens = [] }) {
  const created = [];
  await page.route("**/api/**", async (route) => {
    const r = route.request(),
      u = new URL(r.url());
    let data = {},
      status = 200;
    if (u.pathname === "/api/instances")
      data = {
        instances: instances.map((id) => ({
          id,
          name: "Database " + id,
          memo: "",
          source: "managed",
        })),
      };
    else if (u.pathname === "/api/tokens" && r.method() === "POST") {
      const body = r.postDataJSON();
      created.push(body);
      status = 201;
      data = {
        id: "t" + created.length,
        name: body.name,
        allow_execute: false,
        all_instances: body.instances === undefined,
        instances: body.instances ?? [],
        created_at: "2026-12-10T00:00:00Z",
        token: secret,
      };
    } else if (u.pathname === "/api/tokens") data = { tokens };
    else if (u.pathname === "/api/settings") data = { default_instance: "" };
    await route.fulfill({ status, json: data });
  });
  return created;
}

// adminToken returns the ADMIN_TOKEN the server was started with. The page
// keeps it as its session, and so does a request that sends it as a bearer.
function adminToken() {
  const token = process.env.ADMIN_TOKEN;
  if (!token)
    throw new Error(
      "Set ADMIN_TOKEN to the ADMIN_TOKEN the server was started with.",
    );
  return token;
}

// rpcReply decodes a JSON-RPC reply sent as JSON or as one SSE event.
function rpcReply(text) {
  const data = text.split("\n").find((line) => line.startsWith("data:"));
  return JSON.parse(data ? data.slice("data:".length) : text);
}

// Creating a token shows the addresses that carry it, for every instance the
// API lists, as text and on the clipboard. Only /api is mocked; the page comes
// from the real server at BASE_URL.
test("a new token comes with ready-to-paste MCP addresses", async ({
  page,
  context,
}) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  const created = await mockApi(page, { instances: ["app", "reporting"] });
  const origin = new URL(process.env.BASE_URL).origin;
  const t = (id) => page.getByTestId(id);

  await page.goto(process.env.BASE_URL);
  await t("nav-tokens").click();
  await t("token-add").click();
  await t("token-name").fill("agent");
  await t("token-save").click();
  await expect(t("token-secret")).toHaveText(secret);
  // Unless instances are chosen, the token reaches every instance.
  expect(created).toEqual([{ name: "agent", allow_execute: false }]);

  const base = `${origin}/t/${secret}`;
  await expect(t("token-address-instance")).toContainText("All instances");
  await expect(t("token-client-config")).toHaveText(`${base}/mcp`);
  await t("token-address-instance").click();
  await page.getByRole("option", { name: "Database app", exact: true }).click();
  await expect(t("token-client-config")).toHaveText(`${base}/db/app/mcp`);

  const clipboard = () => page.evaluate(() => navigator.clipboard.readText());
  await t("token-secret")
    .locator("xpath=..")
    .locator(".ant-typography-copy")
    .click();
  await expect.poll(clipboard).toBe(secret);
  await t("token-client-config-copy").locator(".ant-typography-copy").click();
  await expect.poll(clipboard).toBe(`${base}/db/app/mcp`);

  await t("token-addresses-transport").click();
  await page.getByRole("option", { name: "SSE", exact: true }).click();
  await expect(t("token-client-config")).toHaveText(`${base}/db/app/sse`);
  await t("token-client-format").click();
  await page.getByRole("option", { name: "Claude Desktop", exact: true }).click();
  const desktop = JSON.parse(await t("token-client-config").innerText());
  expect(desktop.mcpServers.sql.command).toBe("npx");
  expect(desktop.mcpServers.sql.args).toContain(`${base}/db/app/sse`);
  expect(desktop.mcpServers.sql.args).toContain("sse-only");
  await t("token-client-config-copy").locator(".ant-typography-copy").click();
  await expect
    .poll(async () => JSON.parse(await clipboard()))
    .toEqual(desktop);
  await t("token-client-format").click();
  await page.getByRole("option", { name: "Codex", exact: true }).click();
  await t("token-addresses-transport").click();
  await page.getByRole("option", { name: "HTTP", exact: true }).click();
  await expect(t("token-client-config")).toContainText('[mcp_servers."sql"]');
  await expect(t("token-client-config")).toContainText(`url = "${base}/db/app/mcp"`);
});

// A token can be limited to chosen instances. The list shows what each token
// reaches, and the addresses of a new token cover its instances alone.
test("a token limited to chosen instances gets their addresses alone", async ({
  page,
}) => {
  const created = await mockApi(page, {
    instances: ["app", "reporting"],
    tokens: [
      {
        id: "a",
        name: "reports",
        allow_execute: false,
        all_instances: false,
        instances: ["reporting"],
      },
      {
        id: "w",
        name: "wide",
        allow_execute: true,
        all_instances: true,
        instances: [],
      },
      {
        id: "o",
        name: "orphan",
        allow_execute: false,
        all_instances: false,
        instances: [],
      },
    ],
  });
  const origin = new URL(process.env.BASE_URL).origin;
  const t = (id) => page.getByTestId(id);

  await page.goto(process.env.BASE_URL);
  await t("nav-tokens").click();
  const scope = (name) => t("token-row-" + name).getByTestId("token-scope").getByRole("img");
  await expect(scope("reports")).toHaveAccessibleName("Selected instances");
  await expect(scope("wide")).toHaveAccessibleName("All instances");
  await expect(scope("orphan")).toHaveAccessibleName("No instances");

  await t("token-add").click();
  await t("token-name").fill("agent");
  await page.getByRole("radio", { name: "Selected instances", exact: true }).check();
  // Without an instance, nothing is sent.
  await t("token-save").click();
  await expect(
    page.getByRole("dialog").getByText("Choose at least one instance"),
  ).toBeVisible();
  expect(created).toEqual([]);

  await t("token-instances").locator(".ant-select-selector").click();
  await page
    .locator(".ant-select-item-option")
    .filter({ hasText: "Database reporting" })
    .click();
  // Closing the list leaves the save button clear.
  await t("token-name").click();
  await t("token-save").click();
  await expect(t("token-secret")).toHaveText(secret);
  expect(created).toEqual([
    { name: "agent", allow_execute: false, instances: ["reporting"] },
  ]);

  const base = `${origin}/t/${secret}`;
  await expect(t("token-address-instance")).toContainText("Selected instances");
  await expect(t("token-client-config")).toHaveText(`${base}/mcp`);
  await t("token-address-instance").click();
  await expect(page.getByRole("option", { name: "Database app", exact: true })).toHaveCount(0);
  await page.getByRole("option", { name: "Database reporting", exact: true }).click();
  await expect(t("token-client-config")).toHaveText(`${base}/db/reporting/mcp`);
});

// Against the real server: the address shown for a new token answers MCP
// until the token is revoked. The gateway address needs no instance.
test("real backend serves a shown address until the token is revoked", async ({
  page,
  request,
}) => {
  const base = process.env.BASE_URL;
  await page.addInitScript(
    ([key, value]) => localStorage.setItem(key, value),
    [TOKEN_KEY, adminToken()],
  );
  const t = (id) => page.getByTestId(id);
  const name = "addresses_" + Date.now();

  await page.goto(base);
  await t("nav-tokens").click();
  await t("token-add").click();
  await t("token-name").fill(name);
  await t("token-save").click();
  const secret = (await t("token-secret").innerText()).trim();
  const gateway = await t("token-client-config").innerText();
  expect(gateway).toBe(`${new URL(base).origin}/t/${secret}/mcp`);

  const answer = await request.post(gateway, {
    headers: mcpHeaders,
    data: initialize,
  });
  expect(answer.status()).toBe(200);
  expect(await answer.text()).toContain("serverInfo");

  await page.getByRole("dialog").getByLabel("Close", { exact: true }).click();
  await page.reload();
  await t("token-row-" + name).getByTestId("token-copy").click();
  await expect(t("token-secret")).toHaveText(secret);
  await expect(t("token-client-config")).toHaveText(gateway);
  await page.getByRole("dialog").getByLabel("Close", { exact: true }).click();

  await t("token-row-" + name)
    .getByTestId("token-revoke")
    .click();
  await t("confirm-delete").click();
  await expect(t("token-row-" + name)).toHaveCount(0);
  const refused = await request.post(gateway, {
    headers: mcpHeaders,
    data: initialize,
  });
  expect(refused.status()).toBe(401);
});

// Against the real server: a token created in the UI for one instance lists
// that instance alone, and the fixed address of another answers as a missing
// instance's does.
test("real backend keeps a token to the instances chosen for it", async ({
  page,
  request,
}) => {
  const base = process.env.BASE_URL,
    origin = new URL(base).origin;
  const admin = { Authorization: `Bearer ${adminToken()}` };
  const stamp = Date.now(),
    kept = `scope_a_${stamp}`,
    other = `scope_b_${stamp}`,
    name = `scoped_${stamp}`;
  const dir = mkdtempSync(join(tmpdir(), "sqlmcp-scope-"));
  for (const id of [kept, other]) {
    const made = await request.post(`${base}/api/instances`, {
      headers: admin,
      data: { id, name: "Database " + id, dsn: `sqlite://${join(dir, id + ".db")}` },
    });
    expect(made.status()).toBe(201);
  }
  try {
    await page.addInitScript(
      ([key, value]) => localStorage.setItem(key, value),
      [TOKEN_KEY, adminToken()],
    );
    const t = (id) => page.getByTestId(id);
    await page.goto(base);
    await t("nav-tokens").click();
    await t("token-add").click();
    await t("token-name").fill(name);
    await page.getByRole("radio", { name: "Selected instances", exact: true }).check();
    await t("token-instances").locator(".ant-select-selector").click();
    await page
      .locator(".ant-select-item-option")
      .filter({ hasText: "Database " + kept })
      .click();
    await t("token-name").click();
    await t("token-save").click();
    const secret = (await t("token-secret").innerText()).trim();
    await expect(t("token-row-" + name).getByTestId("token-scope").getByRole("img")).toHaveAccessibleName(
      "Selected instances",
    );

    const gateway = await t("token-client-config").innerText();
    await t("token-address-instance").click();
    await expect(page.getByRole("option", { name: "Database " + other, exact: true })).toHaveCount(0);
    await page.getByRole("option", { name: "Database " + kept, exact: true }).click();
    const opened = await request.post(gateway, {
      headers: mcpHeaders,
      data: initialize,
    });
    expect(opened.status()).toBe(200);
    const listed = await request.post(gateway, {
      headers: {
        ...mcpHeaders,
        "Mcp-Session-Id": opened.headers()["mcp-session-id"],
      },
      data: {
        jsonrpc: "2.0",
        id: 2,
        method: "tools/call",
        params: { name: "list_instances", arguments: {} },
      },
    });
    const reply = rpcReply(await listed.text());
    const ids = JSON.parse(reply.result.content[0].text).instances.map(
      (i) => i.id,
    );
    expect(ids).toEqual([kept]);

    const missing = await request.post(
      `${origin}/t/${secret}/db/missing_${stamp}/mcp`,
      {
        headers: mcpHeaders,
        data: initialize,
      },
    );
    const outside = await request.post(
      `${origin}/t/${secret}/db/${other}/mcp`,
      {
        headers: mcpHeaders,
        data: initialize,
      },
    );
    expect(outside.status()).toBe(404);
    expect(await outside.text()).toBe(await missing.text());
  } finally {
    const tokens = await (
      await request.get(`${base}/api/tokens`, { headers: admin })
    ).json();
    for (const token of tokens.tokens.filter((token) => token.name === name))
      await request.delete(`${base}/api/tokens/${token.id}`, {
        headers: admin,
      });
    for (const id of [kept, other])
      await request.delete(`${base}/api/instances/${id}`, { headers: admin });
  }
});
