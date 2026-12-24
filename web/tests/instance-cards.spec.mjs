import { test, expect } from "@playwright/test";

// The instance cards of the list page, in a real browser: what they say about
// where an instance connects, how they fill the width, and that a connection
// test never moves a button. Only /api is mocked, the way the server answers;
// the page comes from the real server at BASE_URL.

const leak = "password-secret";
const longError =
  "dial tcp 10.0.0.9:3306: connect: connection refused after 3 attempts to reach the reporting replica behind the corporate load balancer; check that the database listens on this address and that the account may connect from this host";

// What the API sends for each instance: a summary and no DSN. The first one
// also carries what the API never sends, because a card draws the fields it
// knows and not whatever arrives.
const instances = [
  {
    id: "orders-pg-7f3a",
    name: "Orders PostgreSQL",
    memo: "read replica",
    driver: "postgres",
    dialect: "PostgreSQL",
    host: "pg.internal.example",
    port: "5432",
    database: "orders",
    user: "reporter",
    source: "managed",
    status: "unknown",
    dsn: `postgres://reporter:${leak}@pg.internal.example/orders?sslpassword=${leak}`,
    password: leak,
    token: leak,
  },
  {
    id: "sales-my-91c2",
    name: "Sales MySQL over IPv6",
    memo: "",
    driver: "mysql",
    dialect: "MySQL",
    host: "2001:db8::1234",
    port: "3307",
    database: "sales",
    user: "app",
    source: "managed",
    status: "available",
  },
  {
    id: "lite-5b10",
    name: "Local SQLite",
    memo: "",
    driver: "sqlite",
    dialect: "SQLite",
    database: "/var/lib/sqlx/data/archive/orders-2026-q4-final.sqlite",
    source: "managed",
    status: "unavailable",
  },
  {
    id: "corp-ms-3d44",
    name: "Corporate SQL Server data warehouse with a name that is much too long to fit on one line",
    memo: "owned by the data platform team; see the runbook before changing anything here",
    driver: "sqlserver",
    dialect: "SQL Server",
    host: "sql-warehouse-01.corp.example.com",
    database: "Sales",
    user: "svc_reporting",
    source: "external",
    status: "unknown",
  },
  {
    id: "bare-ck-0e77",
    name: "",
    memo: "",
    driver: "clickhouse",
    dialect: "ClickHouse",
    host: "ch.internal",
    source: "managed",
    status: "unknown",
  },
];
const [first] = instances;

async function open(page) {
  const requests = [];
  await page.route("**/api/**", async (route) => {
    const r = route.request(),
      path = new URL(r.url()).pathname;
    requests.push(r.method() + " " + path);
    let json = {};
    if (path === "/api/admin/status") json = { state: "ready", password: true };
    else if (path === "/api/instances") json = { instances };
    else if (path === "/api/tokens") json = { tokens: [] };
    else if (path === "/api/settings") json = { default_instance: "" };
    await route.fulfill({ json });
  });
  await page.goto(process.env.BASE_URL);
  await expect(page.getByTestId("instance-row-" + first.id)).toBeVisible();
  return requests;
}

const cardOf = (page, instance) => page.getByTestId("instance-row-" + instance.id);

// The sizes the browsers are tried at, with a mouse and with a finger.
const viewports = [
  { name: "360px", width: 360, height: 780 },
  { name: "768px", width: 768, height: 1024 },
  { name: "1440px", width: 1440, height: 900 },
];
const pointers = [
  { name: "mouse", coarse: false },
  { name: "touch", coarse: true },
];
const matrix = viewports.flatMap((viewport) =>
  pointers.map((pointer) => ({ viewport, pointer, name: `${viewport.name}, ${pointer.name}` })),
);

// page coordinates of every element with a test id, so that scrolling is not
// taken for movement.
const boxesOf = (page, cardId, ids) =>
  page.evaluate(
    ([cardId, ids]) => {
      const card = document.querySelector(`[data-testid="${cardId}"]`);
      const at = (element) => {
        const r = element.getBoundingClientRect();
        return [r.x + scrollX, r.y + scrollY, r.width, r.height];
      };
      return Object.fromEntries([
        ["card", at(card)],
        ...ids.map((id) => [id, at(card.querySelector(`[data-testid="${id}"]`))]),
      ]);
    },
    [cardId, ids],
  );

const actions = [
  "instance-default",
  "instance-test",
  "instance-browse",
  "instance-edit",
  "instance-delete",
];
const row = [...actions, "instance-status"];

for (const { viewport, pointer, name } of matrix) {
  test.describe(name, () => {
    test.use({
      viewport: { width: viewport.width, height: viewport.height },
      hasTouch: pointer.coarse,
      isMobile: pointer.coarse,
    });

    test("the heading and Add are one row, and nothing runs off the page", async ({
      page,
    }) => {
      await open(page);
      expect(await page.evaluate(() => matchMedia("(pointer: coarse)").matches)).toBe(
        pointer.coarse,
      );
      const heading = await page.getByRole("heading", { name: "Instances" }).boundingBox();
      const add = await page.getByTestId("instance-add").boundingBox();
      const middle = (b) => b.y + b.height / 2;
      expect(Math.abs(middle(heading) - middle(add))).toBeLessThan(4);
      expect(add.x).toBeGreaterThan(heading.x + heading.width);
      expect(add.x + add.width).toBeLessThanOrEqual(viewport.width);
      const overflow = await page.evaluate(
        () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
      );
      expect(overflow).toBeLessThanOrEqual(0);
      for (const instance of instances) {
        const card = await cardOf(page, instance).boundingBox();
        expect(card.x, instance.id).toBeGreaterThanOrEqual(0);
        expect(card.x + card.width, instance.id).toBeLessThanOrEqual(viewport.width);
        // Every button is inside the card that it acts on.
        const boxes = await boxesOf(page, "instance-row-" + instance.id, row);
        for (const id of row) {
          const [x, , w] = boxes[id],
            [cardX, , cardW] = boxes.card;
          expect(x, `${instance.id} ${id}: left`).toBeGreaterThanOrEqual(cardX);
          expect(x + w, `${instance.id} ${id}: right`).toBeLessThanOrEqual(cardX + cardW);
        }
        // The status comes after the buttons, on their row: not under them, and
        // not in front. Five 44px buttons and the icon have to fit a phone.
        const [statusX, statusY, , statusH] = boxes["instance-status"];
        const [deleteX, deleteY, deleteW, deleteH] = boxes["instance-delete"];
        expect(statusX, `${instance.id}: status after the buttons`).toBeGreaterThanOrEqual(
          deleteX + deleteW,
        );
        expect(
          Math.abs(statusY + statusH / 2 - (deleteY + deleteH / 2)),
          `${instance.id}: status on the row of the buttons`,
        ).toBeLessThan(4);
      }
    });

    test("cards are large and fill the width", async ({ page }) => {
      await open(page);
      const grid = page.locator(".instance-grid");
      await expect(grid).toHaveCSS("display", "grid");
      await expect(page.getByRole("table")).toHaveCount(0);
      const lefts = new Set();
      for (const instance of instances)
        lefts.add(Math.round((await cardOf(page, instance).boundingBox()).x));
      const columns = lefts.size;
      // 320px is the narrowest a card gets; more fit as the page widens.
      const expected = { 360: 1, 768: 2, 1440: 4 }[viewport.width];
      expect(columns).toBe(expected);
      // The columns share the whole width: no gap is left on the right.
      const rights = [];
      for (const instance of instances) {
        const b = await cardOf(page, instance).boundingBox();
        rights.push(b.x + b.width);
      }
      const main = await page.locator("main").boundingBox();
      const padding = viewport.width <= 600 ? 16 : 32;
      expect(Math.max(...rights)).toBeGreaterThanOrEqual(main.x + main.width - padding - 1);
    });

    test("a card says where it connects and nothing that is secret", async ({ page }) => {
      const requests = await open(page);
      const text = (instance) => cardOf(page, instance).innerText();

      const pg = await text(instances[0]);
      for (const part of ["Orders PostgreSQL", "PostgreSQL", "pg.internal.example:5432", "orders", "reporter", "read replica"])
        expect(pg, part).toContain(part);
      const v6 = await text(instances[1]);
      for (const part of ["Sales MySQL over IPv6", "MySQL", "[2001:db8::1234]:3307", "sales", "app"])
        expect(v6, part).toContain(part);
      const lite = await text(instances[2]);
      for (const part of ["Local SQLite", "SQLite", "/var/lib/sqlx/data/archive/orders-2026-q4-final.sqlite"])
        expect(lite, part).toContain(part);
      expect(lite).not.toContain("[]");
      const corp = await text(instances[3]);
      for (const part of ["SQL Server", "sql-warehouse-01.corp.example.com", "Sales", "svc_reporting", "owned by the data platform team"])
        expect(corp, part).toContain(part);
      // No port was written, so none is made up.
      expect(corp).not.toMatch(/example\.com:/);

      // An instance without a name is called by its ID, and one with a name is
      // not: the ID is for the API.
      const bare = await text(instances[4]);
      expect(bare).toContain("bare-ck-0e77");
      expect(bare).toContain("ch.internal");
      for (const instance of instances.filter((i) => i.name))
        expect(await text(instance), instance.id).not.toContain(instance.id);
      // What is empty is not drawn: no placeholder, no empty line.
      for (const instance of instances) {
        const lines = (await text(instance)).split("\n").map((l) => l.trim());
        expect(lines, instance.id).not.toContain("");
        for (const placeholder of ["undefined", "null", "—", "-", ":"])
          expect(lines, `${instance.id}: ${placeholder}`).not.toContain(placeholder);
      }

      // Nothing secret is in the page: not in its text, its attributes or its
      // tooltips, even for an instance whose data carried it.
      const secretsIn = async () =>
        (await page.evaluate(() => document.documentElement.outerHTML)).includes(leak);
      expect(await secretsIn()).toBe(false);
      for (const id of ["instance-status", "instance-test", "instance-edit"]) {
        await cardOf(page, first).getByTestId(id).hover({ force: true });
        expect(await secretsIn(), id).toBe(false);
      }
      // The list is drawn from the list: no request for each instance's
      // connection, which is for the edit form.
      expect(requests.filter((r) => r.includes("/connection"))).toEqual([]);
    });

    test("a connection test moves nothing, whatever it says", async ({ page }) => {
      await open(page);
      const id = "instance-row-" + first.id;
      const card = cardOf(page, first);
      const testButton = card.getByTestId("instance-test");
      const status = card.getByTestId("instance-status");
      // Every button is a target of at least 44px for a finger.
      if (pointer.coarse)
        for (const action of actions) {
          const b = await card.getByTestId(action).boundingBox();
          expect(b.width, `${action}: width`).toBeGreaterThanOrEqual(44);
          expect(b.height, `${action}: height`).toBeGreaterThanOrEqual(44);
        }

      // The result is the last of the row, after the buttons and not in front
      // of them: on the row of the last button, to its right, or on the row
      // after it.
      const before = await boxesOf(page, id, row);
      const [dx, dy, dw, dh] = before["instance-delete"];
      const [sx, sy, , sh] = before["instance-status"];
      const middle = sy + sh / 2;
      const sameRow = middle >= dy && middle <= dy + dh;
      expect(sameRow ? sx >= dx + dw : middle > dy + dh, "status follows the buttons").toBe(true);
      await expect(status).toHaveText("");

      let release, answer;
      await page.route(`**/api/instances/${first.id}/test`, async (route) => {
        await new Promise((resolve) => (release = resolve));
        await route.fulfill(answer);
      });
      // watch records every layout that the row takes from now on, frame by
      // frame, and says how many different ones there were.
      const watch = () =>
        page.evaluate(
          ([id, ids]) => {
            const card = document.querySelector(`[data-testid="${id}"]`);
            const seen = new Set();
            let running = true;
            const frame = () => {
              const rects = ["card", ...ids].map((key) => {
                const el = key === "card" ? card : card.querySelector(`[data-testid="${key}"]`);
                const r = el.getBoundingClientRect();
                return [key, r.x + scrollX, r.y + scrollY, r.width, r.height];
              });
              seen.add(JSON.stringify(rects));
              if (running) requestAnimationFrame(frame);
            };
            requestAnimationFrame(frame);
            window.__watch = () => {
              running = false;
              return [...seen];
            };
          },
          [id, row],
        );
      const settle = () => page.evaluate(() => window.__watch());
      const flush = () => page.evaluate(() => new Promise((r) => setTimeout(r, 450)));

      const steps = [
        { says: "Connected · 12 ms", kind: "icon-ok", json: { ok: true, latency_ms: 12 } },
        { says: "Connected · 7 ms", kind: "icon-ok", json: { ok: true, latency_ms: 7 } },
        { says: longError, kind: "icon-error", json: { ok: false, error: longError } },
        { says: "Connected", kind: "icon-ok", json: { ok: true } },
      ];
      for (const step of steps) {
        answer = { json: step.json };
        await watch();
        await testButton.click();
        await expect(status).toHaveAttribute("data-status", "pending");
        await expect(status).toHaveAccessibleName("Testing…");
        await expect(testButton).toBeDisabled();
        await expect.poll(() => release !== undefined).toBe(true);
        await flush();
        release();
        release = undefined;
        await expect(status).toHaveAccessibleName(step.says);
        await expect(status.locator("." + step.kind)).toHaveCount(1);
        await expect(testButton).toBeEnabled();
        await flush();
        // One layout throughout: while it was tested, when it answered and
        // after, with the words short or very long.
        const layouts = await settle();
        expect(layouts, `${step.kind}: ${step.says.slice(0, 20)}`).toHaveLength(1);
        expect(JSON.parse(layouts[0]).map(([key, ...box]) => [key, box])).toEqual(
          Object.entries(before),
        );
        // No words came out beside the buttons: all of it is in the icon.
        await expect(status).toHaveText("");
        const text = await card.innerText();
        expect(text).not.toContain("Connected");
        expect(text).not.toContain("refused");
      }
    });

    test("the keyboard reads the result from the icon, and Escape puts it away", async ({
      page,
    }) => {
      await open(page);
      const card = cardOf(page, first);
      const status = card.getByTestId("instance-status");
      await page.route(`**/api/instances/${first.id}/test`, (route) =>
        route.fulfill({ json: { ok: false, error: longError } }),
      );
      await card.getByTestId("instance-test").click();
      await expect(status).toHaveAccessibleName(longError);
      await page.mouse.move(0, 0);
      const tip = page.locator(".ant-tooltip").filter({ hasText: longError });

      // Tab from the last button reaches the icon, which then says it.
      await card.getByTestId("instance-delete").focus();
      await page.keyboard.press("Tab");
      await expect(status).toBeFocused();
      await expect(tip).toBeVisible();
      await expect(tip).toHaveCSS("opacity", "1");
      // Escape hides it and the focus stays where it was.
      await page.keyboard.press("Escape");
      await expect(tip).toBeHidden();
      await expect(status).toBeFocused();
      // Leaving and coming back says it again.
      await page.keyboard.press("Shift+Tab");
      await page.keyboard.press("Tab");
      await expect(status).toBeFocused();
      await expect(tip).toBeVisible();
    });
  });
}
