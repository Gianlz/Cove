// The local UI key gates the API and the WS. It is captured once from a
// ?key= URL (printed in the node's startup log), stored, then stripped from
// the address bar. Everything else flows through the one fetch wrapper below.
const KEY_STORAGE = "cove_key";

const getKey = () => localStorage.getItem(KEY_STORAGE);
const saveKey = (t) => localStorage.setItem(KEY_STORAGE, t);
const clearKey = () => localStorage.removeItem(KEY_STORAGE);

// One-time capture: ?key=<token> in the URL is stored and removed.
(function captureKeyFromURL() {
  const url = new URL(location.href);
  const key = url.searchParams.get("key");
  if (key) {
    saveKey(key);
    url.searchParams.delete("key");
    history.replaceState(null, "", url.pathname + url.search + url.hash);
  }
})();

// One fetch wrapper for the whole app: UI-key header + JSON + error text.
async function api(path, { method = "GET", body, form } = {}) {
  const headers = {};
  const key = getKey();
  if (key) headers["X-Cove-Key"] = key;
  let payload;
  if (form) {
    payload = form;
  } else if (body !== undefined) {
    headers["Content-Type"] = "application/json";
    payload = JSON.stringify(body);
  }
  const res = await fetch(path, { method, headers, body: payload });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) {
    const err = new Error(data.error || res.statusText);
    err.status = res.status;
    throw err;
  }
  return data;
}

export { api, getKey, saveKey, clearKey };