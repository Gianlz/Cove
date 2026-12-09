const getToken = () => localStorage.getItem("cove_token");
const saveToken = (t) => localStorage.setItem("cove_token", t);
const clearToken = () => localStorage.removeItem("cove_token");

// One fetch wrapper for the whole app: bearer auth + JSON + error text.
async function api(path, { method = "GET", body, form } = {}) {
  const headers = {};
  const token = getToken();
  if (token) headers.Authorization = "Bearer " + token;
  let payload;
  if (form) {
    payload = form;
  } else if (body !== undefined) {
    headers["Content-Type"] = "application/json";
    payload = JSON.stringify(body);
  }
  const res = await fetch(path, { method, headers, body: payload });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error || res.statusText);
  return data;
}

export { api, getToken, saveToken, clearToken };