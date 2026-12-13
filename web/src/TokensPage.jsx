import React from "react";
import { Card, Space } from "antd";
import IconButton from "./IconButton.jsx";
import IconIndicator from "./IconIndicator.jsx";
import { AddIcon, ConnectIcon, DeleteIcon, EditIcon, ReadOnlyIcon, ScopeIcon, TokenIcon, WritesIcon, withIcon } from "./icons.jsx";
import { scopeTags } from "./tokenScope.mjs";

export default function TokensPage({ tokens, onAdd, onConnect, onEdit, onRevoke }) {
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
            {tokens.map((t) => (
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
        </>
  );
}

