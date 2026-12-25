import { useState } from "react";
import { api, getContact } from "../../lib/api";
import Avatar, { presenceOf } from "../../components/Avatar";
import { Screen } from "../../components/screens";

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

  const alertBox = error && (
    <p className="notice w-full" role="alert">
      {error}
    </p>
  );

  if (step === "name") {
    return (
      <Screen step={1}>
        <h1 className="title">Pick a username</h1>
        <p>Your friends see this name. There is no account, it is saved on this computer.</p>
        <form onSubmit={submitName} className="grid w-full justify-items-start gap-4">
          <input
            className="input"
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder="2 to 20 characters"
            aria-label="Username"
            autoComplete="off"
            autoFocus
            required
            minLength={2}
            maxLength={20}
          />
          {alertBox}
          <button type="submit" disabled={busy || name.trim().length < 2} className="btn btn-main">
            {busy ? "Saving…" : "Continue"}
          </button>
        </form>
      </Screen>
    );
  }

  return (
    <Screen step={2}>
      <h1 className="title">Add your friends</h1>
      <p>
        Send your code to a friend. When they paste it, they join you and get all your friends. To join someone, paste
        their code here. Both of you need IPv6.
      </p>

      <div className="w-full">
        <label htmlFor="own-code" className="label">
          Your invite code
        </label>
        <div className="mt-1 flex gap-2">
          <input id="own-code" className="input" value={contact} readOnly onFocus={(e) => e.target.select()} />
          <button onClick={copyContact} disabled={!contact} className="btn">
            {copied ? "Copied" : "Copy"}
          </button>
        </div>
      </div>

      <form onSubmit={addFriend} className="w-full">
        <label htmlFor="friend-code" className="label">
          A friend's invite code
        </label>
        <div className="mt-1 flex gap-2">
          <input
            id="friend-code"
            className="input"
            value={code}
            onChange={(e) => setCode(e.target.value)}
            autoComplete="off"
            autoFocus
          />
          <button type="submit" disabled={busy || !code.trim()} className="btn">
            Add
          </button>
        </div>
      </form>

      {alertBox}

      {friends.length > 0 && (
        <ul className="grid max-h-48 w-full gap-1 overflow-y-auto">
          {friends.map((f) => (
            <li
              key={f.id}
              className="flex min-h-12 items-center gap-3 rounded-xl border border-line bg-field pl-3 text-sm"
            >
              <Avatar id={f.id} name={f.name} presence={presenceOf(f)} />
              <span className="truncate">{f.name}</span>
              <span className="text-sm text-soft">{f.online ? "online" : "offline"}</span>
              <button onClick={() => remove(f.id)} aria-label={`Remove ${f.name}`} className="btn btn-sm ml-auto mr-2">
                Remove
              </button>
            </li>
          ))}
        </ul>
      )}

      <button onClick={onDone} className="btn btn-main">
        Enter Cove
      </button>
      {friends.length === 0 && <p className="text-sm text-soft">You can add friends later in Settings.</p>}
    </Screen>
  );
}
