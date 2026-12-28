// How the UI shows what the API reports, kept out of the components so it can
// be tested without a browser.

// Preserve the listed identity when an identifier contains a literal dot or
// quoting character. Ordinary identifiers remain unchanged for compatibility.
export function metadataName(object) {
  const quote = (name) =>
    /^[A-Za-z_][A-Za-z0-9_$]*$/.test(name)
      ? name
      : '"' + name.replaceAll('"', '""') + '"';
  return [object.schema, object.name]
    .filter((x) => x !== undefined && x !== "")
    .map(quote)
    .join(".");
}

// A manual test's progress or result takes precedence over saved availability.
// The label is visible for manual tests and otherwise names the status icon.
export function statusView(instance, tested) {
  if (tested?.pending) return { kind: "unknown", label: "Testing…" };
  if (tested) {
    const duration =
      Number.isFinite(tested.latency_ms) && tested.latency_ms >= 0
        ? ` · ${tested.latency_ms} ms`
        : "";
    return tested.ok
      ? { kind: "ok", label: "Connected" + duration }
      : { kind: "error", label: tested.error || "Connection failed" };
  }
  switch (instance?.status) {
    case "available":
      return { kind: "ok", label: "Available" };
    case "unavailable":
      return { kind: "error", label: "Unavailable" };
    default:
      return { kind: "unknown", label: "Not tested" };
  }
}

// instanceOptions lists instances for a picker by name. Where a name repeats,
// the type and address follow it, and the ID when even those are the same: a
// permission must not go to the wrong database.
export function instanceOptions(instances) {
  const place = (i) => {
    const host = i.host?.includes(":") ? `[${i.host}]` : i.host;
    const server = host && (i.port ? `${host}:${i.port}` : host);
    return [i.dialect, [server, i.database].filter(Boolean).join("/")].filter(Boolean).join(" · ");
  };
  const count = (list, value) => list.filter((x) => x === value).length;
  const names = instances.map((i) => i.name || i.id);
  const full = instances.map((i, n) => [names[n], place(i)].filter(Boolean).join(" · "));
  return instances.map((i, n) => ({
    value: i.id,
    label: count(names, names[n]) === 1 ? names[n] : count(full, full[n]) === 1 ? full[n] : `${full[n]} · ${i.id}`,
  }));
}
