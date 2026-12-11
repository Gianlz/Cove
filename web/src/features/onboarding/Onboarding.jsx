import { useState } from "react";
import { api } from "../../lib/api";
import { IconPlus, IconRadar, IconX } from "../../components/icons";

// First-run flow, two steps: pick a username (stored locally on this node),
// then link friends — auto-discovered over the tailnet, or added by address
// as a fallback. No accounts, no invites: the tailnet is the trust boundary.
export default function Onboarding({ onDone }) {
  const [step, setStep] = useState("name"); // name | friends
  const [name, setName] = useState("");
  const [friends, setFriends] = useState([]);
  const [addr, setAddr] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const input =
    "w-full rounded-lg border border-line bg-pop px-3 py-2 text-txt outline-none transition-colors duration-200 placeholder:text-mute focus:border-[rgba(232,232,230,0.35)]";

  async function submitName(e) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      await api("/api/identity", { method: "POST", body: { name: name.trim() } });
      setFriends(await api("/api/friends"));
      setStep("friends");
    } catch (err) {
      setError(err.message);
    } finally {
      setBusy(false);
    }
  }

  async function scan() {
    setBusy(true);
    setError("");
    try {
      const { added } = await api("/api/discover", { method: "POST" });
      setFriends((prev) => {
        const next = [...prev];
        for (const f of added || []) {
          const i = next.findIndex((x) => x.id === f.id);
          if (i >= 0) next[i] = f;
          else next.push(f);
        }
        return next;
      });
    } catch (err) {
      setError(err.message);
    } finally {
      setBusy(false);
    }
  }

  async function addManual(e) {
    e.preventDefault();
    if (!addr.trim()) return;
    setBusy(true);
    setError("");
    try {
      const f = await api("/api/friends", { method: "POST", body: { addr: addr.trim() } });
      setFriends((prev) => (prev.some((x) => x.id === f.id) ? prev : [...prev, f]));
      setAddr("");
    } catch (err) {
      setError(err.message);
    } finally {
      setBusy(false);
    }
  }

  async function remove(id) {
    try {
      await api(`/api/friends/${id}`, { method: "DELETE" });
      setFriends((prev) => prev.filter((f) => f.id !== id));
    } catch (err) {
      setError(err.message);
    }
  }

  return (
    <div
      className="flex h-full items-center justify-center p-6"
      style={{
        background: "radial-gradient(60% 50% at 50% 10%, rgba(232,232,230,0.05), transparent), #17181a",
      }}
    >
      <div className="fade-in w-full max-w-sm rounded-xl border border-white/[0.08] bg-card p-8 shadow-[0_18px_40px_rgba(0,0,0,0.4)]">
        <h1 className="text-center font-ui text-2xl font-bold tracking-tight text-bright">
          cove<span className="text-ok">.</span>
        </h1>

        {step === "name" ? (
          <form onSubmit={submitName}>
            <p className="mb-6 mt-2 text-center text-sm text-mute">Pick a username. It stays on this node.</p>
            <input
              className={input}
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder="username"
              aria-label="Username"
              autoFocus
              required
              minLength={2}
              maxLength={20}
            />
            {error && (
              <div
                className="mb-4 mt-4 rounded-lg border border-bad/25 bg-bad/10 px-3 py-2 text-sm text-bad"
                role="alert"
              >
                {error}
              </div>
            )}
            <button
              type="submit"
              disabled={busy || name.trim().length < 2}
              className="mt-4 flex h-10 w-full items-center justify-center rounded-lg bg-txt font-ui text-sm font-semibold text-deep transition hover:bg-bright active:scale-[0.98] disabled:cursor-not-allowed disabled:opacity-50"
            >
              {busy ? "…" : "Continue"}
            </button>
          </form>
        ) : (
          <div>
            <p className="mb-4 mt-2 text-center text-sm text-mute">
              Link friends on your tailnet. Cove nodes online in the tailnet show up automatically.
            </p>

            <div className="mb-4 flex max-h-48 flex-col gap-1 overflow-y-auto">
              {friends.length === 0 && <p className="py-2 text-center text-sm text-faint">No friends yet.</p>}
              {friends.map((f) => (
                <div key={f.id} className="flex items-center gap-2 rounded-lg px-2 py-1">
                  <span className={"h-2 w-2 shrink-0 rounded-full " + (f.online ? "bg-ok" : "bg-line")} />
                  <span className="truncate text-sm text-txt">{f.name}</span>
                  <span className="truncate font-ui text-xs text-faint">{f.addr}</span>
                  <div className="flex-1" />
                  <button
                    onClick={() => remove(f.id)}
                    title={`Remove ${f.name}`}
                    aria-label={`Remove ${f.name}`}
                    className="flex h-6 w-6 shrink-0 items-center justify-center rounded text-mute transition hover:text-bad"
                  >
                    <IconX className="h-4 w-4" />
                  </button>
                </div>
              ))}
            </div>

            <div className="mb-4 flex items-center gap-2">
              <input
                className={input + " min-w-0 flex-1"}
                value={addr}
                onChange={(e) => setAddr(e.target.value)}
                placeholder="friend's tailnet hostname"
                aria-label="Friend address"
              />
              <button
                onClick={addManual}
                disabled={busy || !addr.trim()}
                title="Add friend by address"
                aria-label="Add friend by address"
                className="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg border border-line text-mute transition hover:bg-white/[0.06] hover:text-bright disabled:cursor-not-allowed disabled:opacity-50"
              >
                <IconPlus className="h-4 w-4" />
              </button>
              <button
                onClick={scan}
                disabled={busy}
                title="Scan the tailnet for cove nodes"
                aria-label="Scan the tailnet for cove nodes"
                className="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg border border-line text-mute transition hover:bg-white/[0.06] hover:text-bright disabled:cursor-not-allowed disabled:opacity-50"
              >
                <IconRadar className="h-4 w-4" />
              </button>
            </div>

            {error && (
              <div className="mb-4 rounded-lg border border-bad/25 bg-bad/10 px-3 py-2 text-sm text-bad" role="alert">
                {error}
              </div>
            )}

            <button
              onClick={onDone}
              className="flex h-10 w-full items-center justify-center rounded-lg bg-txt font-ui text-sm font-semibold text-deep transition hover:bg-bright active:scale-[0.98]"
            >
              Enter cove
            </button>
          </div>
        )}
      </div>
    </div>
  );
}
