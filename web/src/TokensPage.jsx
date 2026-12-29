import React, { useEffect, useState } from "react";
import { Alert, Card, Space } from "antd";
import IconButton from "./IconButton.jsx";
import IconIndicator from "./IconIndicator.jsx";
import { AddIcon, ConnectIcon, DeleteIcon, DeviceIcon, EditIcon, ReadOnlyIcon, ScopeIcon, TokenIcon, WritesIcon, withIcon } from "./icons.jsx";
import { when } from "./oauth.mjs";
import { instanceOptions } from "./presentation.mjs";
import { scopeTags } from "./tokenScope.mjs";

export default function TokensPage({ tokens, instances, api, onRevokeGrant, onAdd, onConnect, onEdit, onRevoke }) {
  return (
        <>
          <div className="collection-heading">
          <h2>{withIcon(<TokenIcon />, "Access tokens")}</h2>
          <IconButton
            data-testid="token-add"
            type="primary"
            label="Create token"
            icon={<AddIcon />}
            onClick={onAdd}
          />
          </div>
          <section>
            {tokens?.map((t) => (
              <Card
                key={t.id}
                data-testid={"token-row-" + t.name}
                title={t.name}
              >
                <Space wrap>
                <IconIndicator icon={<ReadOnlyIcon />} label="Read" />
                {t.allow_execute && <IconIndicator icon={<WritesIcon />} label="Write" />}
                <span data-testid="token-scope">
                  {scopeTags(t).map(({ kind, label, warning }) => (
                    <IconIndicator
                      key={label}
                      label={label}
                      warning={warning}
                      icon={<ScopeIcon kind={kind} />}
                    />
                  ))}
                </span>
                <Space>
                <IconButton
                  data-testid="token-copy"
                  label="Connect MCP"
                  icon={<ConnectIcon />}
                  onClick={() => onConnect(t)}
                />
                <IconButton
                  data-testid="token-edit"
                  label={t.editable === false || t.format === "jwt" ? "JWT permissions cannot be edited" : "Edit permissions"}
                  icon={<EditIcon />}
                  disabled={t.editable === false || t.format === "jwt"}
                  onClick={() => onEdit(t)}
                />
                <IconButton
                  danger
                  data-testid="token-revoke"
                  label="Revoke"
                  icon={<DeleteIcon />}
                  onClick={() => onRevoke(t)}
                />
                </Space>
                </Space>
              </Card>
            ))}
          </section>
          {tokens && <Grants api={api} tokens={tokens} instances={instances} onRevoke={onRevokeGrant} />}
        </>
  );
}

// Fetch only after the protected lists load. A refreshed token list (including
// after revocation) invalidates this snapshot; an older reply cannot restore it.
function Grants({ api, tokens, instances, onRevoke }) {
  const [snapshot, setSnapshot] = useState({});
  useEffect(() => {
    let active = true;
    api("/oauth/grants").then(
      (data) => { if (active) setSnapshot(data); },
      () => { if (active) setSnapshot({ failed: true }); },
    );
    return () => { active = false; };
  }, [api, tokens]);
  if (snapshot.failed) return <Alert type="error" showIcon message="Could not load OAuth grants." />;
  if (!snapshot.enabled && !snapshot.grants?.length) return null;
  const names = new Map(instanceOptions(instances).map((i) => [i.value, i.label]));
  return (
    <>
      <div className="collection-heading">
        <h2>{withIcon(<ConnectIcon />, "OAuth grants")}</h2>
        {snapshot.enabled && (
          <IconButton data-testid="oauth-device" href="/device" label="Enter device code" icon={<DeviceIcon />} />
        )}
      </div>
      <section className="instance-grid">
        {snapshot.grants?.map((g) => (
          <Card key={g.id} data-testid={"oauth-grant-" + g.id} title={<bdi>{g.client_name || g.client_id}</bdi>}>
            <div className="instance-details">
              <div>{g.instances.map((id) => names.get(id) ?? id).join(", ")}</div>
              <div className="instance-secondary">{g.device ? "Device" : "Application"} · {g.pending
                ? `Approved, not collected yet · ${when(g.created_at)}`
                : `${when(g.created_at)} – ${when(g.expires_at, { time: false })}`}</div>
            </div>
            <Space>
              <IconIndicator icon={<ReadOnlyIcon />} label="Read" />
              {g.allow_execute && <IconIndicator icon={<WritesIcon />} label="Write" />}
              <IconButton danger data-testid="oauth-revoke" label="Revoke grant"
                icon={<DeleteIcon />} onClick={() => onRevoke(g)} />
            </Space>
          </Card>
        ))}
      </section>
    </>
  );
}
