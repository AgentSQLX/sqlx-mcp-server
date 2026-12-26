"""Mocked-browser design audit. Run against Vite via UI_AUDIT_URL (default :5187)."""
import json
import os
import tomllib
from pathlib import Path
from urllib.parse import urlparse
from playwright.sync_api import sync_playwright, expect

BASE = os.environ.get("UI_AUDIT_URL", "http://127.0.0.1:5187")
OUT = Path(os.environ.get("UI_AUDIT_OUT", "/tmp/sqlx-ui-audit-20261213"))
OUT.mkdir(parents=True, exist_ok=True)
SECRET = "sp-0054v5h7pgwk0ho3uvcz0nw8v"
SESSION = "sqlsess_" + "cd" * 32
NAME = "Production analytics / 财务数据库 " + "long-name-" * 8
INSTANCE = dict(id="internal-primary-key", name=NAME, memo="Daily reports", driver="postgres", dialect="PostgreSQL", host="2001:db8::1", port="5432", database="analytics", user="report_reader", source="managed", status="available")
TOKEN = dict(id="opaque-1", name="Reader", format="opaque", editable=True, can_copy=True, allow_execute=False, all_instances=False, instances=[INSTANCE["id"]])
RESULTS = []


def mock(page, auth="ready"):
    state = dict(auth=auth, signed=auth == "ready", tokens=[dict(TOKEN), dict(TOKEN, id="jwt-1", name="Signed JWT", format="jwt", editable=False), dict(TOKEN, id="legacy-1", name="Legacy", can_copy=False)], instances=[dict(INSTANCE)], secret_requests=[])

    def route_handler(route):
        request = route.request
        path = urlparse(request.url).path
        method = request.method
        data = {}
        status = 200
        if path == "/api/admin/status":
            if auth == "unavailable":
                return route.fulfill(status=503, json={"error": "Service unavailable"})
            return route.fulfill(json={"state": "setup" if auth == "setup" and not state["signed"] else "ready", "password": auth != "token"})
        if path in ("/api/admin/login", "/api/admin/setup"):
            state["signed"] = True
            return route.fulfill(json={"token": SESSION, "expires_at": "2099-01-01T00:00:00Z"})
        if not state["signed"]:
            return route.fulfill(status=401, json={"error": "unauthorized"})
        if path == "/api/instances":
            data = {"instances": state["instances"]}
        elif path == "/api/settings":
            data = {"default_instance": INSTANCE["id"]}
        elif path.endswith("/connection"):
            data = {"dsn": "postgres://reader@db.internal:5432/analytics", "has_secret": True}
        elif path.endswith("/test"):
            data = {"ok": True, "latency_ms": 12}
        elif path.endswith("/objects"):
            data = {"objects": [{"name": "orders", "schema": "sales", "type": "table"}, {"name": "daily_reports", "schema": "sales", "type": "view"}]}
        elif path.endswith("/describe"):
            data = {"columns": [{"name": "order_id", "type": "bigint"}]}
        elif path == "/api/tokens" and method == "POST":
            data = dict(TOKEN, **request.post_data_json, token=SECRET)
            data["id"] = "created-" + str(len(state["tokens"]))
            state["tokens"].append({k: v for k, v in data.items() if k != "token"})
        elif path == "/api/tokens":
            data = {"tokens": state["tokens"]}
        elif path.endswith("/secret"):
            state["secret_requests"].append(path)
            data = {"token": SECRET}
        elif path.startswith("/api/tokens/") and method == "PATCH":
            current = next(t for t in state["tokens"] if t["id"] == path.split("/")[-1])
            current.update(request.post_data_json)
            current["all_instances"] = current.get("instances") is None
            data = current
        elif method == "DELETE":
            status = 204
        return route.fulfill(status=status, json=data) if status != 204 else route.fulfill(status=204)

    page.route("**/api/**", route_handler)
    return state


def shot(page, name, width):
    page.wait_for_timeout(400)
    page.screenshot(path=str(OUT / f"{width}-{name}.png"), full_page=True)
    measurements = page.evaluate("""() => ({width: innerWidth, body: document.documentElement.scrollWidth,
      modals: [...document.querySelectorAll('.ant-modal-body')].filter(x=>x.getBoundingClientRect().width).map(x=>({client:x.clientWidth,scroll:x.scrollWidth}))})""")
    RESULTS.append({"screen": name, "width": width, "measurements": measurements})
    if measurements["body"] > width + 1 or any(x["scroll"] > x["client"] + 1 for x in measurements["modals"]):
        print("OVERFLOW", name, width, measurements, flush=True)


def close(page):
    page.get_by_role("dialog").last.get_by_role("button", name="Close", exact=True).click()
    expect(page.get_by_role("dialog")).to_have_count(0)


def select(page, testid, label):
    page.get_by_test_id(testid).click()
    page.locator(".ant-select-item-option").filter(has_text=label).last.click()


with sync_playwright() as p:
    browser = p.chromium.launch(headless=True)
    for width in (360, 768, 1440):
        page = browser.new_page(viewport={"width": width, "height": 1000})
        page.context.grant_permissions(["clipboard-read", "clipboard-write"], origin=BASE)
        page_errors = []
        asset_failures = []
        loaded_assets = []
        page.on("pageerror", lambda error: page_errors.append(str(error)))
        page.on("response", lambda response: asset_failures.append((response.status, response.url)) if "/assets/" in response.url and response.status >= 400 else None)
        page.on("requestfailed", lambda request: asset_failures.append((request.failure, request.url)) if "/assets/" in request.url else None)
        page.on("request", lambda request: loaded_assets.append(request.url) if "/assets/" in request.url else None)
        state = mock(page)
        page.goto(BASE)
        page.wait_for_load_state("networkidle")
        production_assets = any(url.endswith(".js") for url in loaded_assets)
        if production_assets:
            assert any("InstancesPage-" in url for url in loaded_assets), ("Initial instance route did not load its production chunk", loaded_assets, page_errors)
            assert not any("TokensPage-" in url for url in loaded_assets), "Token route loaded before navigation"
        shot(page, "instances", width)
        row = page.get_by_test_id("instance-row-" + INSTANCE["id"])
        button = row.get_by_test_id("instance-test")
        before = button.bounding_box()
        button.click()
        expect(row.get_by_test_id("instance-status")).to_have_attribute("data-status", "success")
        after = button.bounding_box()
        assert before["x"] == after["x"] and before["y"] == after["y"], "Connection test moved button"
        card = row.bounding_box()
        assert after["y"] + after["height"] <= card["y"] + card["height"], "Connection actions extend outside card"
        row.get_by_test_id("instance-browse").click()
        page.get_by_test_id("table-row-orders").click()
        shot(page, "schema", width)
        row.get_by_test_id("instance-edit").click()
        expect(page.get_by_test_id("connection-host")).to_be_visible()
        shot(page, "instance-edit", width)
        close(page)
        page.get_by_test_id("instance-add").click()
        shot(page, "sqlite-memory", width)
        page.get_by_text("File", exact=True).click()
        page.get_by_test_id("connection-path").fill("/data/" + "very-long-directory/" * 10 + "app.sqlite")
        shot(page, "sqlite-file", width)
        page.get_by_test_id("connection-type").click()
        shot(page, "database-picker", width)
        page.get_by_role("button", name="PostgreSQL", exact=True).click()
        page.get_by_text("Advanced parameters", exact=False).click()
        shot(page, "network-advanced", width)
        close(page)
        page.get_by_test_id("admin-change-password").click()
        shot(page, "password", width)
        close(page)
        row.get_by_test_id("instance-delete").click()
        shot(page, "instance-delete", width)
        close(page)
        page.get_by_test_id("nav-tokens").click()
        if production_assets:
            expect(page.get_by_test_id("token-row-Reader")).to_be_visible()
            assert any("TokensPage-" in url for url in loaded_assets), "Token route did not load on navigation"
        shot(page, "tokens", width)
        expect(page.get_by_test_id("token-row-Signed JWT").get_by_test_id("token-edit")).to_be_disabled()
        reader = page.get_by_test_id("token-row-Reader")
        read_icon = reader.get_by_role("img", name="Read", exact=True)
        expect(read_icon).to_have_text("")
        read_icon.hover()
        expect(page.get_by_role("tooltip", name="Read", exact=True)).to_be_visible()
        page.keyboard.press("Escape")
        expect(page.get_by_role("tooltip", name="Read", exact=True)).to_be_hidden()
        page.mouse.move(0, 0)
        scope_icon = reader.get_by_test_id("token-scope").get_by_role("img")
        expect(scope_icon).to_have_accessible_name("Selected instances")
        scope_icon.focus()
        expect(page.get_by_role("tooltip", name="Selected instances", exact=True)).to_be_visible()
        page.keyboard.press("Escape")
        expect(page.get_by_role("tooltip", name="Selected instances", exact=True)).to_be_hidden()
        legacy = page.get_by_test_id("token-row-Legacy").get_by_test_id("token-copy")
        expect(legacy).to_be_enabled()
        expect(legacy).to_have_accessible_name("Connect MCP")
        legacy.click()
        expect(page.get_by_test_id("token-client-config")).to_have_count(0)
        page.get_by_test_id("token-original-input").fill(SECRET)
        expect(page.get_by_test_id("token-client-config")).to_contain_text(SECRET)
        assert not any("legacy-1/secret" in path for path in state["secret_requests"])
        shot(page, "legacy-connect", width)
        close(page)
        page.get_by_test_id("token-row-Reader").get_by_test_id("token-edit").click()
        expect(page.get_by_test_id("token-instances")).to_contain_text(NAME)
        shot(page, "token-edit", width)
        page.get_by_test_id("token-allow-execute").click()
        page.get_by_test_id("token-save").click()
        expect(page.get_by_role("dialog")).to_have_count(0)
        for attempt in range(2):
            page.get_by_test_id("token-row-Reader").get_by_test_id("token-copy").click()
            expect(page.get_by_test_id("token-secret")).to_have_text(SECRET)
            shot(page, f"token-copy-url-{attempt}", width)
            select(page, "token-client-format", "JSON")
            config = page.get_by_test_id("token-client-config")
            bridge = json.loads(config.text_content())["mcpServers"]["sql"]
            assert SECRET not in config.text_content() and BASE + "/mcp" in bridge["args"]
            assert "Authorization:${SQL_MCP_AUTH_HEADER}" in bridge["args"]
            shot(page, f"token-copy-json-{attempt}", width)
            select(page, "token-client-format", "TOML")
            expected_config = config.text_content()
            server = tomllib.loads(expected_config)["mcp_servers"]["sql"]
            assert SECRET not in expected_config
            assert server == {"url": BASE + "/mcp", "bearer_token_env_var": "SQL_MCP_AUTH_TOKEN"}
            page.get_by_test_id("token-client-config-copy").locator(".ant-typography-copy").click()
            actual_config = page.evaluate("navigator.clipboard.readText()")
            # Chromium's execCommand copy omits the final newline.
            assert actual_config.rstrip("\n") == expected_config.rstrip("\n"), (repr(actual_config), repr(expected_config))
            shot(page, f"token-copy-toml-{attempt}", width)
            include = page.get_by_role("checkbox", name="Include token")
            include.check()
            assert tomllib.loads(config.text_content())["mcp_servers"]["sql"]["http_headers"] == {"Authorization": "Bearer " + SECRET}
            select(page, "token-addresses-transport", "SSE (legacy)")
            expect(include).not_to_be_checked()
            server = tomllib.loads(config.text_content())["mcp_servers"]["sql"]
            assert server["env_vars"] == ["SQL_MCP_AUTH_HEADER"] and BASE + "/sse" in server["args"]
            assert SECRET not in config.text_content()
            close(page)
        page.get_by_test_id("token-add").click()
        page.get_by_test_id("token-name").fill("Created token")
        page.get_by_test_id("token-scope-choice").get_by_text("Selected instances", exact=True).click()
        page.get_by_test_id("token-instances").get_by_role("combobox").click()
        expect(page.locator(".ant-select-item-option").filter(has_text=NAME)).to_be_visible()
        shot(page, "token-create", width)
        page.locator(".ant-select-item-option").filter(has_text=NAME).click()
        page.get_by_test_id("token-name").click()
        page.get_by_test_id("token-save").click()
        expect(page.get_by_test_id("token-secret")).to_be_visible()
        close(page)
        page.get_by_test_id("token-row-Reader").get_by_test_id("token-revoke").click()
        shot(page, "token-revoke", width)
        close(page)
        if production_assets:
            loaded_assets.clear()
            page.goto(BASE + "/tokens")
            page.wait_for_load_state("networkidle")
            expect(page.get_by_test_id("token-row-Reader")).to_be_visible()
            assert any("TokensPage-" in url for url in loaded_assets), "Direct token route did not load"
            assert not any("InstancesPage-" in url for url in loaded_assets), "Direct token route loaded the instance page"
        assert not page_errors, page_errors
        assert not asset_failures, asset_failures
        page.close()
        for phase in ("login", "setup", "token", "unavailable"):
            page = browser.new_page(viewport={"width": width, "height": 1000})
            mock(page, phase)
            page.goto(BASE)
            page.wait_for_load_state("networkidle")
            expect(page.get_by_role("dialog")).to_be_visible()
            shot(page, phase, width)
            page.close()
    browser.close()
(OUT / "results.json").write_text(json.dumps(RESULTS, indent=2))
print(f"PASS: {len(RESULTS)} screen captures; results: {OUT}")
