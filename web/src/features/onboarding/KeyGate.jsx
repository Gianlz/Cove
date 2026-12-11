import { useState } from "react";
import { api, saveKey, clearKey } from "../../lib/api";

// Shown when the browser has no UI key (or the stored one was rejected).
// The key is printed in the node's terminal on startup; pasting it here
// validates it against /api/me before storing.
export default function KeyGate({ rejected }) {
  const [key, setKey] = useState("");
  const [error, setError] = useState(rejected ? "That key was rejected — check the node's terminal log." : "");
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
      setError(err.status === 401 ? "That key was rejected — check the node's terminal log." : err.message);
      setBusy(false);
    }
  }

  return (
    <div
      className="flex h-full items-center justify-center p-6"
      style={{
        background: "radial-gradient(60% 50% at 50% 10%, rgba(232,232,230,0.05), transparent), #17181a",
      }}
    >
      <form
        onSubmit={submit}
        className="fade-in w-full max-w-sm rounded-xl border border-white/[0.08] bg-card p-8 shadow-[0_18px_40px_rgba(0,0,0,0.4)]"
      >
        <h1 className="text-center font-ui text-2xl font-bold tracking-tight text-bright">
          cove<span className="text-ok">.</span>
        </h1>
        <p className="mb-6 mt-2 text-center text-sm text-mute">
          Paste the UI key printed in your node's terminal.
        </p>

        <input
          className="w-full rounded-lg border border-line bg-pop px-3 py-2 font-ui text-sm text-txt outline-none transition-colors duration-200 placeholder:text-mute focus:border-[rgba(232,232,230,0.35)]"
          value={key}
          onChange={(e) => setKey(e.target.value)}
          placeholder="UI key"
          autoFocus
          aria-label="UI key"
        />

        {error && (
          <div className="mb-4 mt-4 rounded-lg border border-bad/25 bg-bad/10 px-3 py-2 text-sm text-bad" role="alert">
            {error}
          </div>
        )}

        <button
          type="submit"
          disabled={busy || !key.trim()}
          className="mt-4 flex h-10 w-full items-center justify-center rounded-lg bg-txt font-ui text-sm font-semibold text-deep transition hover:bg-bright active:scale-[0.98] disabled:cursor-not-allowed disabled:opacity-50"
        >
          {busy ? "…" : "Unlock"}
        </button>
      </form>
    </div>
  );
}