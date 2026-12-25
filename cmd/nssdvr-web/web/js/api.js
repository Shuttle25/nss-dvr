// Fetch helpers. A 401 means the session is gone (remote login): go to the login page.
export async function api(path, opts = {}) {
  const o = { cache: "no-store", ...opts };
  if (o.body !== undefined && typeof o.body !== "string") {
    o.body = JSON.stringify(o.body);
    o.headers = { "Content-Type": "application/json", ...(o.headers || {}) };
  }
  const resp = await fetch(path, o);
  if (resp.status === 401) {
    location.href = "/login.html";
    throw new Error("unauthorized");
  }
  return resp;
}

// getJSON returns the parsed body; on an error status it throws an Error whose
// message is the server's JSON "error" field (e.g. "DVR unreachable"), else "HTTP <status>".
export async function getJSON(path, opts) {
  const resp = await api(path, opts);
  if (!resp.ok) throw new Error(await errorText(resp));
  return resp.json();
}

// errorText reads a failed response's JSON "error" field, falling back to "HTTP <status>".
export async function errorText(resp) {
  try {
    const body = await resp.json();
    if (body && typeof body.error === "string" && body.error) return body.error;
  } catch { /* not JSON */ }
  return `HTTP ${resp.status}`;
}

// defaultQuality picks the stream quality when the user has not chosen one:
// remote viewers get Low ("sub"), local ones High ("main"). Without a role
// (info not loaded yet) the page's host name decides.
export function defaultQuality(info, hostname) {
  if (info && info.role) return info.role === "remote" ? "sub" : "main";
  return ["localhost", "127.0.0.1", "[::1]"].includes(hostname) ? "main" : "sub";
}

export function postJSON(path, body) {
  return api(path, { method: "POST", body: body === undefined ? {} : body });
}
