import { useState } from "react";
import { api, saveKey, clearKey } from "../../lib/api";
import { Screen } from "../../components/screens";

// Shown when the browser has no UI key (or the stored one was rejected).
// The key is printed in the node's terminal on startup; pasting it here
// validates it against /api/me before storing.
export default function KeyGate({ rejected }) {
  const [key, setKey] = useState("");
  const [error, setError] = useState(rejected ? "That key was rejected. Copy it again from the node's terminal." : "");
  const [busy, setBusy] = useState(false);

  async function submit(e) {
    e.preventDefault();
    const k = key.trim();
    if (!k) return;
    setBusy(true);
    setError("");
    saveKey(k);
    try {
      await api("/api/me"); // validate before committing to it
      location.reload();
    } catch (err) {
      clearKey();
      setError(err.status === 401 ? "That key was rejected. Copy it again from the node's terminal." : err.message);
      setBusy(false);
    }
  }

  return (
    <Screen>
      <h1 className="title">Unlock Cove</h1>
      <p>Paste the UI key printed in your node's terminal.</p>
      <form onSubmit={submit} className="grid w-full justify-items-start gap-4">
        <input
          className="input"
          value={key}
          onChange={(e) => setKey(e.target.value)}
          placeholder="UI key"
          autoFocus
          autoComplete="off"
          aria-label="UI key"
        />
        {error && (
          <p className="notice w-full" role="alert">
            {error}
          </p>
        )}
        <button type="submit" disabled={busy || !key.trim()} className="btn btn-main">
          {busy ? "Checking…" : "Unlock"}
        </button>
      </form>
    </Screen>
  );
}
