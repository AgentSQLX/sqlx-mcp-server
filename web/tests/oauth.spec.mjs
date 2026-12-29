import { test, expect } from "@playwright/test";

const origin = new URL(process.env.BASE_URL).origin;
const callback = "http://127.0.0.1:45678/return";
const resource = origin + "/mcp";
const client = {
  client_name: "Agent <img src=x onerror=alert(1)>", client_id: "test-client",
  resource, allow_execute: true,
};
const consent = "/oauth/consent?request=opaque";
const shortCode = "ABCD-EFGH";

async function mock(page, options = {}) {
  const state = { pending: [], decisions: [], deletes: [], redirects: [], ...options };
  await page.route("**/*", (route) => {
    const req = route.request();
    const url = new URL(req.url());
    if (url.origin !== origin) {
      state.redirects.push(req.url());
      return route.fulfill({ body: "Mock callback" });
    }
    if (!url.pathname.startsWith("/api/")) return route.continue();
    const path = url.pathname.slice(4);
    const json = (data, status = 200) => route.fulfill({ json: data, status });
    if (path === "/admin/status") return json({ state: "ready", password: true });
    if (path === "/admin/login") return json({ token: "mock-session" });
    if (state.login && req.headers().authorization !== "Bearer mock-session")
      return json({ error: "sign in" }, 401);
    if (path === "/oauth/pending") {
      const body = req.postDataJSON();
      state.pending.push(body);
      return json({
        ...client, request_id: "opaque", offline: true, lifetime: 2592000, expires_at: "2099-01-01T00:00:00Z",
        ...(body.user_code ? { user_code: shortCode } : { redirect_uri: callback }),
        ...state.request,
      });
    }
    if (path === "/instances") return json({ instances: state.instances ?? [
      { id: "app", name: "App" }, { id: "audit", name: "Audit" },
    ] });
    if (path === "/oauth/decision") {
      const body = req.postDataJSON();
      state.decisions.push(body);
      if (state.expire) {
        state.expire = false;
        state.login = true;
        return json({ error: "session expired" }, 401);
      }
      return json({ approved: body.approve, redirect_uri: state.redirect });
    }
    if (path === "/oauth/grants") return json({ enabled: true, grants: state.grants });
    if (req.method() === "DELETE") {
      state.deletes.push(path);
      state.grants = state.grants.filter((g) => path !== `/oauth/grants/${g.id}`);
      return route.fulfill({ status: 204 });
    }
    if (path === "/tokens") return json({ tokens: [{ id: "key", name: "Static" }] });
    return json({});
  });
  return state;
}

async function signIn(page) {
  await page.getByTestId("admin-token-input").fill("mock password");
  await page.getByTestId("admin-token-submit").click();
}

test("consent waits for login and an explicit scope; read-only and no automatic approval", async ({ page }) => {
  const redirect = callback + "?code=result&state=s";
  const state = await mock(page, { login: true, redirect });
  const t = (id) => page.getByTestId(id);
  await page.goto(origin + consent);
  await expect(page.getByRole("dialog")).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(t("admin-sign-in")).toBeVisible();
  expect(state.decisions).toEqual([]);
  await t("admin-sign-in").click();
  await signIn(page);
  await expect(page.getByText(client.client_name, { exact: true })).toBeVisible();
  await expect(page.locator("img")).toHaveCount(0);
  await expect(t("oauth-approve")).toBeDisabled();
  // Words, not icons: a phone shows no tooltip that would tell them apart.
  await expect(t("oauth-approve")).toHaveText("Approve");
  await expect(t("oauth-deny")).toHaveText("Deny");
  await expect(t("oauth-summary")).toHaveText("Read-only access for 30 days");
  await expect(t("oauth-allow-execute")).toHaveAttribute("aria-checked", "false");
  expect(state.pending).toEqual([{ request_id: "opaque" }]);
  expect(state.decisions).toEqual([]);
  await t("oauth-instances").click();
  await page.locator(".ant-select-item-option").getByText("App").click();
  await page.keyboard.press("Escape");
  await t("oauth-approve").click();
  await expect(page).toHaveURL(redirect);
  expect(state.decisions).toEqual([{ request_id: "opaque", approve: true, instances: ["app"], allow_execute: false }]);
});

test("the only instance is selected already, and approval still takes a click", async ({ page }) => {
  const state = await mock(page, { instances: [{ id: "app", name: "App" }], redirect: callback + "?code=x&state=s" });
  await page.goto(origin + consent);
  await expect(page.getByTestId("oauth-instances")).toContainText("App");
  await page.getByTestId("oauth-allow-execute").click();
  await expect(page.getByTestId("oauth-summary")).toHaveText("Read and write access for 30 days");
  expect(state.decisions).toEqual([]);
  await page.getByTestId("oauth-approve").click();
  await expect(page).toHaveURL(/code=x/);
  expect(state.decisions).toEqual([{ request_id: "opaque", approve: true, instances: ["app"], allow_execute: true }]);
});

test("denial can return to the same callback without selecting any instance", async ({ page }) => {
  const redirect = callback + "?error=access_denied&state=s";
  const state = await mock(page, { redirect });
  await page.goto(origin + consent);
  await page.getByTestId("oauth-deny").click();
  await expect(page).toHaveURL(redirect);
  expect(state.decisions).toEqual([{ request_id: "opaque", approve: false }]);
});

test("fixed targets stay locked; changed callbacks never open", async ({ page }) => {
  const state = await mock(page, {
    request: { instance: "audit", allow_execute: false }, redirect: callback + "/other?code=x",
  });
  await page.goto(origin + consent);
  const scope = page.getByTestId("oauth-instances");
  await expect(scope).toContainText("Audit");
  await expect(scope.locator("input")).toBeDisabled();
  await expect(page.getByTestId("oauth-allow-execute")).toHaveCount(0);
  await page.getByTestId("oauth-approve").click();
  await expect(page.getByRole("alert")).toContainText("callback");
  expect(state.decisions).toEqual([{ request_id: "opaque", approve: true, instances: ["audit"], allow_execute: false }]);
  expect(state.redirects).toEqual([]);
});

test("device never looks up URL codes, shows the entered code and ignores redirects", async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 640 });
  const state = await mock(page, { redirect: callback + "?code=x" });
  const t = (id) => page.getByTestId(id);
  await page.goto(origin + "/device?user_code=OTHER");
  await expect(t("device-code")).toHaveValue("");
  expect(state.pending).toEqual([]);
  await t("device-code").fill(shortCode);
  await t("device-lookup").click();
  await expect(t("oauth-deny")).toBeVisible();
  expect(state.pending).toEqual([{ user_code: shortCode }]);
  await expect(page.getByText(shortCode, { exact: true })).toBeVisible();
  await expect(t("oauth-approve")).toBeDisabled();
  await t("oauth-instances").click();
  await page.locator(".ant-select-item-option").getByText("Audit").click();
  await page.keyboard.press("Escape");
  await t("oauth-allow-execute").click();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(320);
  await t("oauth-approve").click();
  await expect(t("oauth-result")).toContainText("Approved");
  expect(state.decisions).toEqual([{ request_id: "opaque", approve: true, instances: ["audit"], allow_execute: true }]);
  expect(state.redirects).toEqual([]);
});

test("an expired session forces fresh review without replaying approval", async ({ page }) => {
  const state = await mock(page, { expire: true, request: { instance: "audit" } });
  const t = (id) => page.getByTestId(id);
  await page.goto(origin + consent);
  await t("oauth-allow-execute").click();
  await t("oauth-approve").click();
  await signIn(page);
  await expect(t("oauth-allow-execute")).toHaveAttribute("aria-checked", "false");
  expect(state.decisions).toHaveLength(1);
  await t("oauth-deny").click();
  await expect(page.getByRole("alert")).toContainText("callback");
  expect(state.decisions[1]).toEqual({ request_id: "opaque", approve: false });
});

test("missing and duplicate browser request IDs never start approval", async ({ page }) => {
  const state = await mock(page);
  for (const path of ["/oauth/consent", consent + "&request=another"]) {
    await page.goto(origin + path);
    await expect(page.getByRole("alert")).toContainText("Invalid");
  }
  expect(state.pending).toEqual([]);
  expect(state.decisions).toEqual([]);
});

test("a device code cannot load a browser request or approve an unrelated code", async ({ page }) => {
  const state = await mock(page, { request: { user_code: "WXYZ-1234" } });
  await page.goto(origin + "/device?request=opaque");
  await page.getByTestId("device-code").fill(shortCode);
  await page.getByTestId("device-lookup").click();
  await expect(page.getByRole("alert")).toContainText("Invalid");
  await expect(page.getByTestId("oauth-approve")).toHaveCount(0);
  await page.getByTestId("device-retry").click();
  state.request = { user_code: null, redirect_uri: callback };
  await page.getByTestId("device-code").fill(shortCode);
  await page.getByTestId("device-lookup").click();
  await expect(page.getByRole("alert")).toContainText("Invalid");
  expect(state.pending).toEqual([{ user_code: shortCode }, { user_code: shortCode }]);
  expect(state.decisions).toEqual([]);
});

test("an enabled service offers manual device entry even before its first grant", async ({ page }) => {
  const state = await mock(page, { grants: [] });
  await page.goto(origin + "/tokens");
  await page.getByTestId("oauth-device").click();
  await expect(page).toHaveURL(origin + "/device");
  await expect(page.getByTestId("device-code")).toHaveValue("");
  expect(state.pending).toEqual([]);
});

test("only grants can be revoked in the grants section; static keys retain their actions", async ({ page }) => {
  const grants = ["one", "two"].map((id) => ({ ...client, id, instances: ["app"],
    created_at: "2026-01-01T00:00:00Z", expires_at: "2099-01-01T00:00:00Z", device: id === "one", pending: id === "one" }));
  const state = await mock(page, { grants });
  const t = (id) => page.getByTestId(id);
  await page.goto(origin + "/tokens");
  await expect(t("token-row-Static").getByTestId("token-copy")).toBeVisible();
  const row = t("oauth-grant-one");
  await expect(row).toContainText("Device");
  await expect(row).toContainText("not collected yet");
  await expect(t("oauth-grant-two")).not.toContainText("not collected");
  await expect(row).toContainText("App"); // the instance by name
  await expect(row).not.toContainText("test-client"); // an opaque ID tells no one anything
  await expect(row).not.toContainText("T00:00:00Z");
  await expect(row.getByRole("button")).toHaveCount(1);
  await row.getByTestId("oauth-revoke").click();
  expect(state.deletes).toEqual([]);
  await t("confirm-delete").click();
  await expect(row).toHaveCount(0);
  await expect(t("oauth-grant-two")).toBeVisible();
  expect(state.deletes).toEqual(["/oauth/grants/one"]);
});
