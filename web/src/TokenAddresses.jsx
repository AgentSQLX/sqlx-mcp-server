import React, { useState } from "react";
import { Alert, Checkbox, Select, Space, Typography } from "antd";
import { connectionConfig, HEADER_ENV, TOKEN_ENV } from "./mcpUrls.mjs";

const formats = [
  { value: "url", label: "URL", title: "Address only" },
  { value: "json", label: "JSON", title: "Claude Desktop · mcp-remote" },
  { value: "toml", label: "TOML", title: "Codex" },
];

export default function TokenAddresses({ token, ids, all = true, instances = [] }) {
  const [transport, setTransport] = useState("mcp");
  const [format, setFormat] = useState("url");
  const [selected, setSelected] = useState("");
  const [includeToken, setIncludeToken] = useState(false);
  const instance = ids.includes(selected) ? selected : "";
  const names = new Map(instances.map((i) => [i.id, i.name || i.id]));
  const direct = format === "toml" && transport === "mcp";
  const hint = direct ? `${TOKEN_ENV} = <token>` : `${HEADER_ENV} = Bearer <token>`;
  let config, error;
  try {
    config = connectionConfig({ origin: location.origin, token, instance, format, transport, includeToken });
  } catch (e) {
    error = e.message;
  }
  return (
    <div className="token-addresses" data-testid="token-addresses">
      <Space wrap style={{ display: "flex", marginBottom: 12 }}>
        <Select
          aria-label="Instance"
          data-testid="token-address-instance"
          value={instance}
          onChange={setSelected}
          style={{ minWidth: 150, maxWidth: "100%" }}
          options={[
            { value: "", label: all ? "All instances" : "Selected instances" },
            ...ids.map((id) => ({ value: id, label: names.get(id) || id })),
          ]}
        />
        <Select
          aria-label="Client format"
          data-testid="token-client-format"
          value={format}
          onChange={(value) => { setIncludeToken(false); setFormat(value); }}
          options={formats}
          style={{ width: 96 }}
        />
        <Select
          aria-label="Transport"
          data-testid="token-addresses-transport"
          value={transport}
          onChange={(value) => { setIncludeToken(false); setTransport(value); }}
          options={[{ value: "mcp", label: "HTTP", title: "Streamable HTTP" }, { value: "sse", label: "SSE (legacy)" }]}
          style={{ width: 132 }}
        />
      </Space>
      {error ? (
        <Alert type="error" showIcon message={error} />
      ) : (
        <>
          {format === "url" ? (
            <Typography.Text type="secondary">Includes token</Typography.Text>
          ) : (
            <div className="token-auth">
              <Checkbox checked={includeToken} onChange={(e) => setIncludeToken(e.target.checked)}>
                Include token
              </Checkbox>
              <Typography.Text type="secondary">
                {includeToken ? "Plaintext in config" : <code>{hint}</code>}
              </Typography.Text>
            </div>
          )}
          <Typography.Paragraph
            key={`${format}-${transport}-${instance}-${includeToken}`}
            copyable={{ text: config }}
            data-testid="token-client-config-copy"
          >
            <pre data-testid="token-client-config">{config}</pre>
          </Typography.Paragraph>
        </>
      )}
    </div>
  );
}
