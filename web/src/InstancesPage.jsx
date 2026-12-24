import React from "react";
import { Alert, Button, Card, Tag, Tooltip, Typography } from "antd";
import IconButton from "./IconButton.jsx";
import { AddIcon, BrowseIcon, DefaultIcon, DeleteIcon, EditIcon, InstanceIcon, IsDefaultIcon, NextIcon, ObjectIcon, StatusIcon, TestIcon, withIcon } from "./icons.jsx";
import { statusView } from "./presentation.mjs";
import { useTooltip } from "./useTooltip.js";

// Keep status in a fixed slot; details are available on hover and focus, and
// Escape puts them away.
function InstanceStatus({ instance, tested }) {
  const { kind, label } = statusView(instance, tested);
  const { tooltip, target } = useTooltip();
  const marks = {
    "data-testid": "instance-status",
    "data-status": tested?.pending ? "pending" : tested?.ok ? "success" : "unknown",
    "aria-label": label,
  };
  return (
    <Tooltip title={label} {...tooltip}>
      <span className="instance-status" role="status" aria-live="polite" tabIndex={0} {...marks} {...target}>
        <StatusIcon kind={kind} />
      </span>
    </Tooltip>
  );
}
export default function InstancesPage({ instances, def, status, browse, objects, cursor, metadata, columns, onAdd, onDefault, onTest, onBrowse, onEdit, onDelete, onDescribe, onNext }) {
  return (
        <>
          <div className="collection-heading">
          <h2>{withIcon(<InstanceIcon />, "Instances")}</h2>
          <IconButton
            type="primary"
            data-testid="instance-add"
            label="Add instance"
            icon={<AddIcon />}
            onClick={onAdd}
          />
          </div>
          <section className="instance-grid">
            {instances.map((i) => (
              <Card
                key={i.id}
                data-testid={"instance-row-" + i.id}
                title={i.name || i.id}
              >
                <div className="instance-details">
                  <Tag>{i.dialect || i.driver || "—"}</Tag>
                  {i.host && <div title="Host and port">{i.host.includes(":") ? `[${i.host}]` : i.host}{i.port ? `:${i.port}` : ""}</div>}
                  {i.database && <div title="Database">{i.database}</div>}
                  {i.user && <div title="User">{i.user}</div>}
                  {i.memo && <div className="instance-secondary">{i.memo}</div>}
                </div>
                <div className="instance-actions">
                  <span
                    data-testid="instance-default-state"
                    data-default={String(def === i.id)}
                  >
                    <IconButton
                      data-testid="instance-default"
                      label={def === i.id ? "Default instance" : "Set default"}
                      icon={def === i.id ? <IsDefaultIcon /> : <DefaultIcon />}
                      onClick={() => onDefault(i)}
                    />
                  </span>
                  {/* Drop pending hover timers with the button they belong to.
                      A tap may synthesize mouseenter but never mouseleave. */}
                  <IconButton
                    key={status[i.id]?.pending ? "testing" : "idle"}
                    data-testid="instance-test"
                    label="Test connection"
                    icon={<TestIcon />}
                    loading={!!status[i.id]?.pending}
                    disabled={!!status[i.id]?.pending}
                    onClick={() => onTest(i)}
                  />
                  <IconButton
                    data-testid="instance-browse"
                    label="Browse schema"
                    icon={<BrowseIcon />}
                    onClick={() => onBrowse(i.id)}
                  />
                  <IconButton
                    data-testid="instance-edit"
                    label="Edit"
                    icon={<EditIcon />}
                    disabled={i.source && i.source !== "managed"}
                    onClick={() => onEdit(i)}
                  />
                  <IconButton
                    danger
                    data-testid="instance-delete"
                    label="Delete"
                    icon={<DeleteIcon />}
                    disabled={i.source && i.source !== "managed"}
                    onClick={() => onDelete(i)}
                  />
                  <InstanceStatus instance={i} tested={status[i.id]} />
                </div>
              </Card>
            ))}
          </section>
          {browse && (
            <Card title={withIcon(<BrowseIcon />, instances.find((i) => i.id === browse.id)?.name || "Tables and views")}>
              <div className="schema-objects">
              {objects.map((o, n) => (
                <Button
                  key={n}
                  data-testid={"table-row-" + o.name}
                  icon={<ObjectIcon kind={o.kind} type={o.type} />}
                  onClick={() => onDescribe(o)}
                >
                  {o.kind === "table_group"
                    ? o.prefix + " (possible shards: " + o.member_count + ")"
                    : o.schema
                      ? `${o.schema}.${o.name}`
                      : o.name}
                </Button>
              ))}
              {cursor && (
                <IconButton
                  data-testid="table-next"
                  label="Next page"
                  icon={<NextIcon />}
                  onClick={onNext}
                />
              )}
              </div>
              {objects.length === 0 && !metadata.loading && <Typography.Text type="secondary">No tables or views</Typography.Text>}
              {metadata.loading && (
                <p data-testid="metadata-progress" role="status">Loading metadata…</p>
              )}
              {metadata.error && (
                <Alert data-testid="metadata-error" type="error" showIcon message={metadata.error} />
              )}
              {columns && (
                <pre data-testid="table-columns">
                  {JSON.stringify(columns, null, 2)}
                </pre>
              )}
            </Card>
          )}
        </>
  );
}

