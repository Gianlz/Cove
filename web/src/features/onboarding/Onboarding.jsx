import { useState } from "react";
import { api, getContact } from "../../lib/api";
import { IconPlus, IconX } from "../../components/icons";

// First-run flow, two steps: pick a username (stored locally on this node),
// then link friends by exchanging contact codes. No accounts, no invites:
// each side adds the other's code.
export default function Onboarding({ onDone }) {
  const [step, setStep] = useState("name"); // name | friends
  const [name, setName] = useState("");
  const [friends, setFriends] = useState([]);
  const [contact, setContact] = useState("");
  const [copied, setCopied] = useState(false);
  const [code, setCode] = useState("");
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
      setContact((await getContact()).code);
      setStep("friends");
    } catch (err) {
      setError(err.message);
    } finally {
      setBusy(false);
    }
  }

  async function copyContact() {
    try {
      await navigator.clipboard.writeText(contact);
      setCopied(true);
      setTimeout(() => setCopied(false), 1500);
    } catch (err) {
      setError(err.message);
    }
  }

  async function addFriend(e) {
    e.preventDefault();
    if (!code.trim()) return;
    setBusy(true);
    setError("");
    try {
      const f = await api("/api/friends", { method: "POST", body: { code: code.trim() } });
      setFriends((prev) => (prev.some((x) => x.id === f.id) ? prev : [...prev, f]));
      setCode("");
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
              Send your code to a friend: when they paste it they join you and get all your friends, nothing to add on
              your side. To join someone, paste their code here. (IPv6 required.)
            </p>

            <label className="mb-1 block font-ui text-xs text-faint">Your invite code</label>
            <div className="mb-4 flex items-center gap-2">
              <input
                className={input + " min-w-0 flex-1 font-ui text-xs"}
                value={contact}
                readOnly
                aria-label="Your invite code"
                onFocus={(e) => e.target.select()}
              />
              <button
                onClick={copyContact}
                disabled={!contact}
                className="h-10 shrink-0 rounded-lg border border-line px-3 font-ui text-xs text-mute transition hover:bg-white/[0.06] hover:text-bright disabled:cursor-not-allowed disabled:opacity-50"
              >
                {copied ? "Copied" : "Copy"}
              </button>
            </div>

            <div className="mb-4 flex max-h-48 flex-col gap-1 overflow-y-auto">
              {friends.length === 0 && <p className="py-2 text-center text-sm text-faint">No friends yet.</p>}
              {friends.map((f) => (
                <div key={f.id} className="flex items-center gap-2 rounded-lg px-2 py-1">
                  <span className={"h-2 w-2 shrink-0 rounded-full " + (f.online ? "bg-ok" : "bg-line")} />
                  <span className="truncate text-sm text-txt">{f.name}</span>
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

            <form onSubmit={addFriend} className="mb-4 flex items-center gap-2">
              <input
                className={input + " min-w-0 flex-1"}
                value={code}
                onChange={(e) => setCode(e.target.value)}
                placeholder="Paste a friend's invite code to join"
                aria-label="Friend's contact code"
                autoFocus
              />
              <button
                type="submit"
                disabled={busy || !code.trim()}
                title="Add friend"
                aria-label="Add friend"
                className="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg border border-line text-mute transition hover:bg-white/[0.06] hover:text-bright disabled:cursor-not-allowed disabled:opacity-50"
              >
                <IconPlus className="h-4 w-4" />
              </button>
            </form>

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
