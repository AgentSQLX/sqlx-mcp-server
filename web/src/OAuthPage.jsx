import React, { useEffect, useState } from "react";
import { Alert, Button, Card, Input, Select, Space, Spin, Switch } from "antd";
import { AuthRequired } from "./adminApi.mjs";
import { callbackURL, duration } from "./oauth.mjs";
import { instanceOptions } from "./presentation.mjs";
import IconButton from "./IconButton.jsx";
import { ConnectIcon, DeviceIcon, NextIcon, SignInIcon, withIcon } from "./icons.jsx";
import "./oauth.css";

// Device codes must be entered here, never taken from a link: typing it is how
// the administrator shows that the device is theirs. A browser request,
// conversely, must not open the device flow.
export default function OAuthPage({ api, device }) {
  if (window.self !== window.top) return <Alert type="error" message="Open SQLX in a separate window." />;
  const ids = new URLSearchParams(location.search).getAll("request");
  return (
    <main className="oauth">
      <Card title={device ? withIcon(<DeviceIcon />, "Connect a device") : withIcon(<ConnectIcon />, "Authorize application")}>
        {device ? <Device api={api} /> : ids.length === 1 && ids[0] ? (
          <Request api={api} query={{ request_id: ids[0] }} />
        ) : <Alert type="error" message="Invalid authorization request." />}
      </Card>
    </main>
  );
}

function Device({ api }) {
  const [code, setCode] = useState("");
  const [query, setQuery] = useState(null);
  if (query) return <Request api={api} query={query} onReset={() => setQuery(null)} />;
  return (
    <form onSubmit={(event) => {
      event.preventDefault();
      if (code.trim()) setQuery({ user_code: code.trim() });
    }}>
      <label>
        Code shown on the device you are setting up
        <Space.Compact block>
          <Input data-testid="device-code" autoComplete="off" autoCapitalize="characters" spellCheck={false}
            placeholder="XXXX-XXXX" value={code} onChange={(event) => setCode(event.target.value)} />
          <IconButton data-testid="device-lookup" type="primary" htmlType="submit"
            label="Review device" icon={<NextIcon />} disabled={!code.trim()} />
        </Space.Compact>
      </label>
    </form>
  );
}

function Request({ api, query, onReset }) {
  const [pending, setPending] = useState(null);
  const [message, setMessage] = useState("");
  const [result, setResult] = useState("");
  const device = !!query.user_code;

  async function review() {
    setMessage("");
    setPending(null);
    try {
      const p = await api("/oauth/pending", "POST", query);
      const matches = device
        ? p.user_code && p.user_code.replaceAll("-", "") === query.user_code.toUpperCase().replace(/[\s-]/g, "")
        : !p.user_code && p.request_id === query.request_id;
      if (!p.request_id || !matches) throw Error("Invalid authorization request.");
      const { instances = [] } = await api("/instances");
      setPending({ ...p, choices: instances });
    } catch (error) {
      setMessage(error.message);
    }
  }
  useEffect(() => { review(); }, []);

  async function decide(decision) {
    try {
      const data = await api("/oauth/decision", "POST", {
        request_id: pending.request_id, ...decision,
      }, { renew: false });
      if (data.approved !== decision.approve) throw Error("Unconfirmed decision.");
      if (!device) {
        const url = callbackURL(pending.redirect_uri, data.redirect_uri);
        if (!url) throw Error("Invalid callback. Return to the application manually.");
        location.replace(url);
      }
      setResult(data.approved ? "Approved" : "Denied");
      setPending(null);
    } catch (error) {
      // Never replay approval when signing in again, or keep the previous
      // selection around for another admin. Review from scratch instead.
      if (error.status === 401 || error instanceof AuthRequired) return review();
      setPending(null);
      setMessage(error.message);
    }
  }

  if (result) return <Alert data-testid="oauth-result" type={result === "Approved" ? "success" : "info"} showIcon message={`${result}. You may close this page.`} />;
  if (message) return (
    <Alert role="alert" type="error" message={message} action={
      <IconButton data-testid={device ? "device-retry" : "admin-sign-in"}
        label={device ? "Enter code again" : "Retry sign-in"} icon={<SignInIcon />} onClick={onReset || review} />
    } />
  );
  if (!pending) return <Spin aria-label="Loading request" />;
  return <Review pending={pending} device={device} decide={decide} />;
}

function Review({ pending: p, device, decide }) {
  const [writes, setWrites] = useState(false);
  const [selected, setSelected] = useState(p.choices.length === 1 ? [p.choices[0].id] : []);
  const [busy, setBusy] = useState(false);
  const fixed = !!p.instance;
  const ids = fixed ? [p.instance] : selected;
  const canApprove = ids.length > 0 && ids.every((id) => p.choices.some((i) => i.id === id));
  function submit(approve) {
    if (busy || (approve && !canApprove)) return;
    setBusy(true);
    decide(approve ? { approve, instances: ids, allow_execute: writes } : { approve });
  }
  return (
    <>
      <p className="oauth-client">
        <strong><bdi>{p.client_name || p.client_id}</bdi></strong> asks for access to <bdi>{p.resource}</bdi>
        {device
          ? <strong className="oauth-code">{p.user_code}</strong>
          : <span className="instance-secondary">Returns to <bdi>{p.redirect_uri}</bdi></span>}
      </p>
      <Alert type="warning" showIcon message={device
        ? "Approve only if you are setting up this device now and it shows this code."
        : "Approve only what you started. The name is not verified."} />
      <label>
        Instances
        <Select mode="multiple" data-testid="oauth-instances" placeholder="Choose instances"
          aria-label="Instances" disabled={fixed || busy} value={ids} onChange={setSelected}
          options={instanceOptions(p.choices)} />
      </label>
      {p.allow_execute && (
        <label className="oauth-writes">Allow writes
          <Switch aria-label="Allow writes" data-testid="oauth-allow-execute"
            checked={writes} disabled={busy} onChange={setWrites} />
        </label>
      )}
      <p data-testid="oauth-summary">{writes ? "Read and write" : "Read-only"} access for {duration(p.lifetime)}</p>
      {/* The one place where an icon alone will not do: a phone shows no
          tooltip, and the two answers must not be confused. */}
      <Space>
        <Button data-testid="oauth-deny" danger disabled={busy} onClick={() => submit(false)}>Deny</Button>
        <Button data-testid="oauth-approve" type="primary" disabled={busy || !canApprove} onClick={() => submit(true)}>Approve</Button>
      </Space>
    </>
  );
}
