// A decision can add OAuth response parameters, never choose where to send
// them. Compare the raw callback too; URL parsing can silently rewrite paths.
export function callbackURL(registered, target) {
  if (typeof registered !== "string" || typeof target !== "string") return null;
  const loopback = /^http:\/\/(?:127\.0\.0\.1|\[::1\]|localhost):([0-9]+)(?:\/[^?#\\\s]*)?$/;
  const port = Number(loopback.exec(registered)?.[1]);
  if (!(port > 0 && port <= 65535) || !URL.canParse(target)) return null;
  if (!target.startsWith(registered + "?") || target.includes("#")) return null;
  const params = new URL(target).searchParams;
  return params.get("code") || params.get("error") ? target : null;
}

// duration words how long a grant lasts, given in seconds.
export function duration(seconds) {
  const [size, unit] = seconds >= 86400 ? [86400, "day"] : seconds >= 3600 ? [3600, "hour"] : [60, "minute"];
  const n = Math.round(seconds / size);
  return `${n} ${unit}${n === 1 ? "" : "s"}`;
}

// when shows a timestamp of the API in the reader's own time and language, or
// its date alone.
export function when(timestamp, { time = true, locale } = {}) {
  return new Date(timestamp).toLocaleString(locale, { dateStyle: "medium", timeStyle: time ? "short" : undefined });
}
