import { ChangePasswordDialog, SignInDialog } from "./AdminDialogs.jsx";
import IconButton from "./IconButton.jsx";
import {
  AddIcon,
  BrandIcon,
  ConnectIcon,
  DeleteIcon,
  EditIcon,
  InstanceIcon,
  PasswordIcon,
  SaveIcon,
  SignInIcon,
  SignOutIcon,
  TokenIcon,
  withIcon,
} from "./icons.jsx";
import { instanceOptions, metadataName } from "./presentation.mjs";
import { addressIds, scopeRequest } from "./tokenScope.mjs";
import {
  AuthRequired,
  SignedOut,
  createAdminApi,
  storageTokenStore,
} from "./adminApi.mjs";
import { createSignIn, loadStatus } from "./adminSession.mjs";
import {
  defaultName,
  editForm,
  isDirty,
  newInstance,
  saveRequest,
} from "./connection.mjs";
import React, { useState as S, useEffect, useRef, lazy, Suspense } from "react";
import { createRoot } from "react-dom/client";
import {
  Input,
  Modal,
  Radio,
  Select,
  Switch,
  Space,
  Spin,
  Alert,
  Typography,
} from "antd";
import "antd/dist/reset.css";
import "./style.css";
const InstancesPage = lazy(() => import("./InstancesPage.jsx"));
const TokensPage = lazy(() => import("./TokensPage.jsx"));
const OAuthPage = lazy(() => import("./OAuthPage.jsx"));
const ConnectionFields = lazy(() => import("./ConnectionFields.jsx"));
const TokenAddresses = lazy(() => import("./TokenAddresses.jsx"));
const loadingForm = <div role="status" aria-label="Loading form"><Spin size="small" /></div>;

// The session that signing in gave stays in this browser until sign-out;
// the password itself is never kept. Reading localStorage can throw when site
// data is blocked; the store then keeps the session in memory.
let browserStorage;
try {
  browserStorage = window.localStorage;
} catch {
  browserStorage = undefined;
}
const tokenStore = storageTokenStore(browserStorage);
const browserFetch = (url, init) => window.fetch(url, init);
function App() {
  const [login, setLogin] = S(null);
  const client = useRef(null), signIn = useRef(null);
  client.current ??= createAdminApi({
    fetch: browserFetch,
    store: tokenStore,
    login: (reason) => new Promise((resolve) => setLogin({ reason, resolve })),
  });
  signIn.current ??= createSignIn({ fetch: browserFetch });
  // answerLogin ends the prompt with the session that signing in gave, or with
  // nothing when the user gave up.
  function answerLogin(token) {
    login?.resolve(token);
    setLogin(null);
  }
  // Consent is a standalone page. It shares the admin session but never
  // starts the management lists or their navigation and mutation handlers.
  const device = location.pathname === "/device";
  return (
    <>
      {device || location.pathname === "/oauth/consent" ? (
        <Suspense fallback={loadingForm}>
          <OAuthPage api={client.current.api} device={device} />
        </Suspense>
      ) : <Management client={client.current} />}
      <SignInDialog
        prompt={login}
        flow={signIn.current}
        onSignedIn={answerLogin}
        onCancel={() => answerLogin(null)}
      />
    </>
  );
}

function Management({ client }) {
  const { api, request, signOut: forgetToken, changePassword } = client;
  const [authNeeded, setAuthNeeded] = S(false),
    [admin, setAdmin] = S(null),
    [changing, setChanging] = S(false),
    [changed, setChanged] = S(false);
  const adminTurn = useRef(0);
  // refreshAdmin asks the server about its admin password. Only the latest
  // answer counts, and none after a sign-out.
  async function refreshAdmin() {
    const turn = ++adminTurn.current;
    const status = await loadStatus(browserFetch);
    if (adminTurn.current === turn) setAdmin(status);
  }
  const savingRef = useRef(false);
  const deletingRef = useRef(false);
  const [deleting, setDeleting] = S(false);
  const copyTurn = useRef(0);
  const [saving, savingState] = S(false);
  const metadataTurn = useRef(0);
  const [metadata, setMetadata] = S({ loading: false, error: "" });
  function clearMetadata() {
    metadataTurn.current++;
    setMetadata({ loading: false, error: "" });
    CL(null);
  }
  const testTurns = useRef(new Map());
  function discardTest(id) {
    testTurns.current.delete(id);
    ST((s) => {
      const next = { ...s };
      delete next[id];
      return next;
    });
  }
  async function testInstance(instance) {
    const id = instance.id;
    if (testTurns.current.has(id)) return;
    const turn = {};
    testTurns.current.set(id, turn);
    ST((s) => ({ ...s, [id]: { pending: true } }));
    try {
      const result = await api("/instances/" + encodeURIComponent(id) + "/test", "POST");
      if (testTurns.current.get(id) === turn)
        ST((s) => ({
          ...s,
          [id]: instance.source === "external" ? { ...result, latency_ms: undefined } : result,
        }));
    } catch (e) {
      if (testTurns.current.get(id) !== turn || e instanceof SignedOut) return;
      ST((s) => ({ ...s, [id]: { ok: false, error: e.message } }));
      if (e instanceof AuthRequired) throw e;
    } finally {
      if (testTurns.current.get(id) === turn) testTurns.current.delete(id);
    }
  }
  // A later dialog or navigation supersedes a pending Edit, even if the
  // other dialog has already closed by the time the response arrives.
  const editTurn = useRef(0);
  function cancelEditLoad() {
    editTurn.current++;
  }
  const [view, V] = S(location.pathname === "/tokens" ? "tokens" : "instances"),
    [instances, I] = S([]),
    [tokens, T] = S(null),
    [def, D] = S(""),
    [error, E] = S(""),
    [form, F] = S(null),
    [issued, Q] = S(null),
    [del, X] = S(null),
    [status, ST] = S({}),
    [browse, B] = S(null),
    [objects, O] = S([]),
    [cursor, C] = S(""),
    [columns, CL] = S(null);
  async function run(fn) {
    try {
      E("");
      setAuthNeeded(false);
      await fn();
    } catch (e) {
      // A reply that arrived after sign-out is dropped without a message.
      if (e instanceof SignedOut) return;
      E(e.message);
      setAuthNeeded(e instanceof AuthRequired);
    }
  }
  // signOut forgets the session and everything loaded with it. Replies to
  // requests still in flight are dropped, so nothing comes back on screen.
  function signOut() {
    copyTurn.current++;
    cancelEditLoad();
    forgetToken();
    adminTurn.current++;
    setAdmin(null);
    setChanging(false);
    setChanged(false);
    I([]);
    T(null);
    X(null);
    D("");
    testTurns.current.clear();
    ST({});
    B(null);
    O([]);
    C("");
    clearMetadata();
    Q(null);
    run(start);
  }
  // openEdit opens the Edit dialog of an instance with its saved connection,
  // which the server shows without its secrets. A connection it cannot show
  // that way leaves the name and the notes to edit. The dialog does not open
  // over another one opened meanwhile.
  async function openEdit(i) {
    const turn = ++editTurn.current;
    let stored;
    try {
      stored = await api(
        "/instances/" + encodeURIComponent(i.id) + "/connection",
      );
    } catch (e) {
      if (turn !== editTurn.current) return;
      if (e.status !== 422) throw e;
      stored = { hidden: e.message };
    }
    if (turn === editTurn.current) F((open) => open ?? editForm(i, stored));
  }
  async function load() {
    const [a, b, c] = await Promise.all([
      api("/instances"),
      api("/tokens"),
      api("/settings"),
    ]);
    I(a.instances || []);
    T(b.tokens || []);
    D(c.default_instance || "");
  }
  // start loads what the page shows once it is signed in: the lists, and what
  // the server says about its password, which decides whether it can be changed.
  async function start() {
    await load();
    await refreshAdmin();
  }
  useEffect(() => {
    const back = () => {
      copyTurn.current++;
      cancelEditLoad();
      V(location.pathname === "/tokens" ? "tokens" : "instances");
      B(null);
      clearMetadata();
      Q(null);
      F(null);
      X(null);
    };
    window.addEventListener("popstate", back);
    run(start);
    return () => window.removeEventListener("popstate", back);
  }, []);
  function nav(v) {
    copyTurn.current++;
    cancelEditLoad();
    V(v);
    B(null);
    clearMetadata();
    Q(null);
    history.pushState({}, "", "/" + v);
  }
  async function listing(id, cur = "", group = "") {
    clearMetadata();
    const turn = metadataTurn.current;
    const p = new URLSearchParams({ page_size: "1000" });
    if (cur) p.set("cursor", cur);
    if (group) p.set("group_id", group);
    try {
      const d = await api(
        "/instances/" + encodeURIComponent(id) + "/objects?" + p,
      );
      if (turn !== metadataTurn.current) return;
      B({ id, group });
      O(d.objects || []);
      C(d.next_cursor || "");
    } catch (e) {
      if (turn === metadataTurn.current) throw e;
    }
  }
  async function describeObject(o) {
    if (o.kind === "table_group") return listing(browse.id, "", o.group_id);
    clearMetadata();
    const turn = metadataTurn.current;
    setMetadata({ loading: true, error: "" });
    try {
      const d = await api(
        "/instances/" + encodeURIComponent(browse.id) + "/objects/describe?" +
        new URLSearchParams({
          object_name: metadataName(o),
          object_type: o.type || "table",
        }),
      );
      if (turn !== metadataTurn.current) return;
      CL(d);
      setMetadata({ loading: false, error: "" });
    } catch (e) {
      if (turn !== metadataTurn.current || e instanceof SignedOut) return;
      setMetadata({ loading: false, error: e.message });
      if (e instanceof AuthRequired) throw e;
    }
  }
  return (
    <main>
      <header>
        <div>
          <Typography.Title level={2}>
            {withIcon(<BrandIcon />, "SQLX")}
          </Typography.Title>
        </div>
        <Space>
          <IconButton
            data-testid="nav-instances"
            label="Instances"
            icon={<InstanceIcon />}
            aria-current={view === "instances" ? "page" : undefined}
            onClick={() => nav("instances")}
          />
          <IconButton
            data-testid="nav-tokens"
            label="Access tokens"
            icon={<TokenIcon />}
            aria-current={view === "tokens" ? "page" : undefined}
            onClick={() => nav("tokens")}
          />
          {admin?.ok && admin.password && (
            <IconButton
              data-testid="admin-change-password"
              label="Change password"
              icon={<PasswordIcon />}
              onClick={() => {
                cancelEditLoad();
                setChanged(false);
                setChanging(true);
              }}
            />
          )}
          <IconButton
            data-testid="admin-sign-out"
            label="Sign out"
            icon={<SignOutIcon />}
            onClick={signOut}
          />
        </Space>
      </header>
      {error && !form && (
        <Alert
          type="error"
          showIcon
          message={error}
          action={
            authNeeded && (
              <IconButton
                size="small"
                data-testid="admin-sign-in"
                label="Sign in"
                icon={<SignInIcon />}
                onClick={() => run(start)}
              />
            )
          }
          closable
          onClose={() => E("")}
        />
      )}
      {changed && (
        <Alert
          type="success"
          showIcon
          data-testid="admin-password-changed"
          message="Password changed"
          closable
          onClose={() => setChanged(false)}
        />
      )}
      <Suspense fallback={<div role="status" aria-label="Loading page"><Spin /></div>}>
        {view === "instances" ? (
          <InstancesPage instances={instances} def={def} status={status} browse={browse} objects={objects} cursor={cursor} metadata={metadata} columns={columns}
            onAdd={() => { cancelEditLoad(); F(newInstance()); }}
            onDefault={(i) => run(async () => { await api("/settings/default", "PUT", { instance: i.id }); await load(); })}
            onTest={(i) => run(() => testInstance(i))}
            onBrowse={(id) => run(() => listing(id))}
            onEdit={(i) => run(() => openEdit(i))}
            onDelete={(i) => { cancelEditLoad(); X({ path: "/instances/" + encodeURIComponent(i.id), instance: true, name: i.name || i.id }); }}
            onDescribe={(o) => run(() => describeObject(o))}
            onNext={() => run(() => listing(browse.id, cursor, browse.group))}
          />
        ) : (
          <TokensPage tokens={tokens} instances={instances} api={api}
            onRevokeGrant={(g) => X({ path: "/oauth/grants/" + encodeURIComponent(g.id), grant: true, name: g.client_name || g.client_id })}
            onAdd={() => { Q(null); F({ kind: "token", name: "", allow_execute: false, all_instances: true, instances: [] }); }}
            onConnect={(t) => run(async () => {
              const turn = ++copyTurn.current;
              if (t.can_copy === false) { Q({ ...t, token: "" }); return; }
              const secret = await api("/tokens/" + encodeURIComponent(t.id) + "/secret");
              if (turn === copyTurn.current) Q({ ...t, ...secret });
            })}
            onEdit={(t) => F({ ...t, kind: "token", edit: true })}
            onRevoke={(t) => X({ path: "/tokens/" + encodeURIComponent(t.id), name: t.name })}
          />
        )}
      </Suspense>
      <Modal
        open={!!form}
        title={
          form?.kind === "token"
            ? withIcon(<TokenIcon />, form.edit ? "Edit access token" : "Create access token")
            : form?.edit
              ? withIcon(<EditIcon />, "Edit instance")
              : withIcon(<AddIcon />, "Add instance")
        }
        onCancel={() => F(null)}
        footer={null}
        destroyOnHidden
      >
        {form && error && <Alert type="error" showIcon message={error} />}
        {form && (
          <form
            onSubmit={(e) => {
              e.preventDefault();
              if (savingRef.current) return;
              savingRef.current = true;
              savingState(true);
              run(async () => {
                if (form.kind === "token") {
                  const r = await api(form.edit ? "/tokens/" + encodeURIComponent(form.id) : "/tokens", form.edit ? "PATCH" : "POST", {
                    name: form.name,
                    allow_execute: form.allow_execute,
                    ...(form.edit && !form.all_instances && form.instances.length === 0 ? { instances: [] } : scopeRequest({
                      all: form.all_instances,
                      ids: form.instances,
                    })),
                    ...(form.edit && form.all_instances ? { instances: null } : {}),
                  });
                  if (!form.edit) Q(r);
                } else {
                  const { path, method, body } = saveRequest(form);
                  await api(path, method, body);
                  if (form.edit && isDirty(form)) {
                    discardTest(form.id);
                    if (browse?.id === form.id) {
                      clearMetadata();
                      B(null);
                    }
                  }
                }
                F(null);
                await load();
              }).finally(() => {
                savingRef.current = false;
                savingState(false);
              });
            }}
          >
            <label>
              {form.kind === "instance" ? "Instance name" : "Token name"}
              <Input
                required={form.kind === "token"}
                placeholder={form.kind === "instance" ? defaultName(form) : ""}
                data-testid={form.kind + "-name"}
                value={form.name}
                onChange={(e) => F({ ...form, name: e.target.value })}
              />
            </label>
            {form.kind === "instance" ? (
              <>
                <Suspense fallback={loadingForm}><ConnectionFields form={form} set={F} request={request} /></Suspense>
                <label>
                  Notes
                  <Input
                    value={form.memo}
                    onChange={(e) => F({ ...form, memo: e.target.value })}
                  />
                </label>
              </>
            ) : (
              <>
                <label>
                  Allow writes{" "}
                  <Switch
                    aria-label="Allow writes"
                    data-testid="token-allow-execute"
                    checked={form.allow_execute}
                    onChange={(v) => F({ ...form, allow_execute: v })}
                  />
                </label>
                <Radio.Group
                  data-testid="token-scope-choice"
                  value={form.all_instances ? "all" : "some"}
                  onChange={(e) =>
                    F({ ...form, all_instances: e.target.value === "all" })
                  }
                  options={[
                    {
                      value: "all",
                      label: "All instances",
                    },
                    {
                      value: "some",
                      label: "Selected instances",
                      disabled: instances.length === 0,
                    },
                  ]}
                />
                {!form.all_instances && (
                  <label data-testid="token-instances">
                    Instances
                    <Select
                      mode="multiple"
                      style={{ width: "100%" }}
                      placeholder="Choose instances"
                      value={form.instances}
                      onChange={(ids) => F({ ...form, instances: ids })}
                      options={instanceOptions(instances)}
                    />
                  </label>
                )}
              </>
            )}
            <IconButton
              type="primary"
              htmlType="submit"
              loading={saving}
              disabled={
                form.kind === "instance" &&
                (!form.edit || isDirty(form)) &&
                (!form.dsn || !!form.parseError)
              }
              data-testid={form.kind + "-save"}
              label="Save"
              icon={<SaveIcon />}
            />
          </form>
        )}
      </Modal>
      <Modal
        open={!!issued}
        title={withIcon(<ConnectIcon />, `Connect MCP${issued?.name ? " · " + issued.name : ""}`)}
        onCancel={() => { copyTurn.current++; Q(null); }}
        footer={null}
        destroyOnHidden
      >
        {issued && <>
        {issued.can_copy === false && <label>
          Original token
          <Input.Password
            aria-label="Original token"
            aria-describedby="token-original-help"
            autoComplete="off"
            data-testid="token-original-input"
            value={issued.token}
            onChange={(event) => Q({ ...issued, token: event.target.value })}
          />
          <Typography.Text id="token-original-help" type="secondary">Only its hash was stored. Paste the original token.</Typography.Text>
        </label>}
        {issued.token && <>
        {issued.can_copy !== false && <Typography.Paragraph copyable={{ text: issued.token }}>
          <code data-testid="token-secret">{issued.token}</code>
        </Typography.Paragraph>}
        <Suspense fallback={loadingForm}><TokenAddresses
          key={issued.id}
          token={issued.token}
          all={issued.all_instances !== false}
          ids={addressIds(issued, instances.map((i) => i.id))}
          instances={instances}
        /></Suspense></>}
        </>}
      </Modal>
      <Modal
        open={!!del}
        title={withIcon(<DeleteIcon />, `${del?.instance ? "Delete" : "Revoke"} ${del?.name || ""}?`)}
        onCancel={() => { if (!deletingRef.current) X(null); }}
        footer={
          <IconButton
            danger
            data-testid="confirm-delete"
            label={del?.instance ? "Delete instance" : del?.grant ? "Revoke grant" : "Revoke token"}
            icon={<DeleteIcon />}
            loading={deleting}
            disabled={deleting}
            onClick={() => {
              if (deletingRef.current) return;
              deletingRef.current = true;
              setDeleting(true);
              run(async () => {
                await api(del.path, "DELETE");
                if (del.instance) discardTest(del.path.split("/").pop());
                X(null);
                Q(null);
                clearMetadata();
                B(null);
                await load();
              }).finally(() => {
                deletingRef.current = false;
                setDeleting(false);
              });
            }}
          />
        }
      >
        {del?.instance && (
          <p data-testid="delete-instance-tokens">
            This also removes its token grants.
          </p>
        )}
      </Modal>
      <ChangePasswordDialog
        open={changing}
        changePassword={changePassword}
        onChanged={() => {
          setChanging(false);
          setChanged(true);
          refreshAdmin();
        }}
        onClose={() => setChanging(false)}
      />
    </main>
  );
}
createRoot(document.getElementById("root")).render(<App />);
