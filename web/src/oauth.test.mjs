import assert from "node:assert/strict";
import test from "node:test";
import { callbackURL, duration, when } from "./oauth.mjs";

const callback = "http://127.0.0.1:54321/oauth/callback";

test("only the exact registered loopback callback can receive a decision", () => {
  for (const host of ["127.0.0.1", "[::1]", "localhost"]) {
    const url = callback.replace("127.0.0.1", host);
    for (const query of ["code=abc&state=s%2F1", "error=access_denied&state=s"]) {
      const target = `${url}?${query}`;
      assert.equal(callbackURL(url, target), target);
    }
  }
});

test("reject foreign, ambiguous, or changed destinations even if a result contains a code", () => {
  for (const url of [
    "https://example.org/callback", "http://localhost.evil/callback",
    "http://127.0.0.1@evil.test/", "http://evil.test@127.0.0.1/",
    "http://localhost/callback", "http://localhost:0/", "http://localhost:65536/",
    "http://localhost:80/callback?fixed=1", "http://localhost:80/#fragment",
    "http://127.0.0.1:123@localhost:99/", "http://[::]:123/", "http://localhost.evil:123/",
    "https://localhost:123/", "javascript:alert(1)", "//127.0.0.1/callback", "not a URL",
    "http://127.0.0.1/path#fragment", null, undefined,
  ]) assert.equal(callbackURL(url, `${url}?code=abc`), null);
  for (const url of [
    callback.replace("54321", "54322"), callback + "/more", callback + "#fragment",
    callback.replace("127.0.0.1", "localhost"), callback.replace("http:", "https:"),
    "https://example.org/", "javascript:alert(1)", null, undefined,
  ]) assert.equal(callbackURL(callback, url), null);
});

test("a lifetime reads as days, hours or minutes", () => {
  for (const [seconds, text] of [[30 * 86400, "30 days"], [86400, "1 day"], [3600, "1 hour"], [7200, "2 hours"], [600, "10 minutes"]])
    assert.equal(duration(seconds), text);
});

test("a timestamp is shown without seconds or zone noise", () => {
  const at = "2026-12-28T11:53:51.070547Z", locale = "en-US";
  assert.match(when(at, { locale }), /^Dec 2[789], 2026, \d{1,2}:\d{2}\s[AP]M$/);
  assert.match(when(at, { locale, time: false }), /^Dec 2[789], 2026$/);
});
