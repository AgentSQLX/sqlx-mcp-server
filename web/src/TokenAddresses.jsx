import React, { useState } from "react";
import { Select, Space, Typography } from "antd";
import { connectionConfig, mcpAddresses } from "./mcpUrls.mjs";

// One selected endpoint and format keep copying compact.
export default function TokenAddresses({ token, ids, all = true, instances = [] }) {
  const [transport, setTransport] = useState("mcp");
  const [format, setFormat] = useState("url");
  const [selected, setSelected] = useState("");
  const addresses = mcpAddresses(location.origin, token, ids, transport);
  const endpoint = addresses.instances.find(({ id }) => id === selected);
  const url = endpoint?.url || addresses.gateway;
  const names = new Map(instances.map((instance) => [instance.id, instance.name || instance.id]));
  const config = connectionConfig({ format, url, transport });
  return (
    <div className="token-addresses" data-testid="token-addresses">
      <Space wrap style={{ marginBottom: 12 }}>
        <Select
          aria-label="Instance"
          data-testid="token-address-instance"
          value={endpoint ? selected : ""}
          onChange={setSelected}
          style={{ minWidth: 150, maxWidth: "100%" }}
          options={[
            { value: "", label: all ? "All instances" : "Selected instances" },
            ...addresses.instances.map(({ id }) => ({ value: id, label: names.get(id) || id })),
          ]}
        />
        <Select
          aria-label="Client format"
          data-testid="token-client-format"
          value={format}
          onChange={setFormat}
          options={[
            { value: "url", label: "URL" },
            { value: "claude-desktop", label: "Claude Desktop" },
            { value: "codex", label: "Codex" },
          ]}
          style={{ minWidth: 150 }}
        />
        <Select
          aria-label="Transport"
          data-testid="token-addresses-transport"
          value={transport}
          onChange={setTransport}
          options={[{ value: "mcp", label: "HTTP" }, { value: "sse", label: "SSE" }]}
          style={{ width: 90 }}
        />
      </Space>
      <Typography.Paragraph copyable={{ text: config }} data-testid="token-client-config-copy">
        <pre data-testid="token-client-config">{config}</pre>
      </Typography.Paragraph>
    </div>
  );
}
