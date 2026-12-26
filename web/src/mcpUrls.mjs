import { isWellFormed } from "./passwordPolicy.mjs";

export const TOKEN_ENV = "SQL_MCP_AUTH_TOKEN";
export const HEADER_ENV = "SQL_MCP_AUTH_HEADER";

function segment(value, field) {
  if (typeof value !== "string" || !value || value === "." || value === ".." ||
      /[\x00-\x1f\x7f]/.test(value) || !isWellFormed(value)) {
    throw new Error(`Invalid ${field}.`);
  }
  return encodeURIComponent(value);
}

// The browser supplies location.origin. Never derive a header endpoint by
// stripping a credential from a URL supplied by the caller.
function httpOrigin(origin) {
  const root = String(origin ?? "").replace(/\/+$/, "");
  if (!URL.canParse(root)) throw new Error("Invalid server origin.");
  const url = new URL(root);
  if (!["http:", "https:"].includes(url.protocol) || url.origin !== root) {
    throw new Error("Expected an HTTP or HTTPS origin without credentials or a path.");
  }
  return url;
}

// Claude Desktop runs a local stdio command. Codex needs the same bridge only
// for legacy SSE. mcp-remote, not a shell, expands the header at startup.
function bridgeArgs(endpoint, transport) {
  const args = [
    "-y", "mcp-remote@0.19.1", endpoint.href, "--no-oauth",
    "--transport", transport === "sse" ? "sse-only" : "http-only",
    "--header", `Authorization:\${${HEADER_ENV}}`,
  ];
  if (endpoint.protocol === "http:") args.push("--allow-http");
  return args;
}

// Only the URL-only compatibility format carries a credential in its path.
// Structured templates use the client's environment unless explicitly opted in.
export function connectionConfig({ origin, token, instance = "", format = "url",
  transport = "mcp", includeToken = false, name = "sql" }) {
  if (transport !== "mcp" && transport !== "sse") throw new Error("Unknown transport.");
  const endpoint = httpOrigin(origin);
  const prefix = instance === "" ? "" : `/db/${segment(instance, "instance")}`;
  const path = `${prefix}/${transport}`;
  if (format === "url") return `${endpoint.origin}/t/${segment(token, "token")}${path}`;
  if (format !== "json" && format !== "toml") throw new Error("Unknown client format.");
  if (endpoint.protocol === "http:" && !/^(localhost|127(?:\.\d+){3}|\[::1\])$/.test(endpoint.hostname)) {
    throw new Error("Open this page over HTTPS to export a Bearer configuration.");
  }
  // RFC 6750 b64token. In particular no line breaks or variable references in
  // a pasted legacy token. Never echo the bad value in a validation message.
  if (typeof token !== "string" || !/^[A-Za-z0-9._~+\/-]+=*$/.test(token)) {
    throw new Error("Invalid Bearer token.");
  }
  endpoint.pathname = path;
  const table = `[mcp_servers.${JSON.stringify(name)}]`;
  if (format === "toml" && transport === "mcp") {
    const auth = includeToken
      ? `http_headers = { Authorization = ${JSON.stringify(`Bearer ${token}`)} }`
      : `bearer_token_env_var = "${TOKEN_ENV}"`;
    return `${table}\nurl = ${JSON.stringify(endpoint.href)}\n${auth}\n`;
  }

  const args = bridgeArgs(endpoint, transport);
  if (format === "json") {
    const server = { command: "npx", args };
    if (includeToken) server.env = { [HEADER_ENV]: `Bearer ${token}` };
    return JSON.stringify({ mcpServers: { [name]: server } }, null, 2);
  }
  const auth = includeToken
    ? `env = { ${HEADER_ENV} = ${JSON.stringify(`Bearer ${token}`)} }`
    : `env_vars = ["${HEADER_ENV}"]`;
  return `${table}\ncommand = "npx"\nargs = ${JSON.stringify(args)}\n${auth}\n`;
}
