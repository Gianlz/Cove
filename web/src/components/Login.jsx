import { useState } from "react";
import { api, saveToken } from "../api";

export default function Login({ onAuthed }) {
  const [mode, setMode] = useState("login"); // login | register
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [invite, setInvite] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  async function submit(e) {
    e.preventDefault();
    setError("");
    setBusy(true);
    try {
      const path = mode === "login" ? "/api/login" : "/api/register";
      const body = mode === "login" ? { username, password } : { username, password, invite };
      const data = await api(path, { method: "POST", body });
      saveToken(data.token);
      await onAuthed(data);
    } catch (err) {
      setError(err.message);
    } finally {
      setBusy(false);
    }
  }

  const input =
    "w-full rounded-lg border border-line bg-pop px-3 py-2 text-txt outline-none transition-colors duration-200 placeholder:text-mute focus:border-[rgba(232,232,230,0.35)]";
  const label = "mb-2 font-ui text-xs font-semibold uppercase tracking-widest text-mute";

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
          {mode === "login" ? "Welcome back — sign in to keep talking." : "Join with an invite code from a member."}
        </p>

        <div className="mb-4">
          <label className={label} htmlFor="login-user">Username</label>
          <input
            id="login-user"
            className={input}
            value={username}
            onChange={(e) => setUsername(e.target.value)}
            autoFocus
            required
          />
        </div>
        <div className="mb-4">
          <label className={label} htmlFor="login-pass">Password</label>
          <input
            id="login-pass"
            className={input}
            type="password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            required
          />
        </div>
        {mode === "register" && (
          <div className="mb-4">
            <label className={label} htmlFor="login-invite">Invite code</label>
            <input
              id="login-invite"
              className={input}
              value={invite}
              onChange={(e) => setInvite(e.target.value)}
              required
            />
          </div>
        )}

        {error && (
          <div className="mb-4 rounded-lg border border-bad/25 bg-bad/10 px-3 py-2 text-sm text-bad" role="alert">
            {error}
          </div>
        )}

        <button
          type="submit"
          disabled={busy}
          className="flex h-10 w-full items-center justify-center rounded-lg bg-txt font-ui text-sm font-semibold text-deep transition hover:bg-bright active:scale-[0.98] disabled:cursor-not-allowed disabled:opacity-50"
        >
          {busy ? "…" : mode === "login" ? "Sign In" : "Create Account"}
        </button>
        <button
          type="button"
          onClick={() => {
            setMode(mode === "login" ? "register" : "login");
            setError("");
          }}
          className="mt-4 w-full text-center font-ui text-xs text-mute transition-colors hover:text-dim"
        >
          {mode === "login" ? "Need an account? Register" : "Already have an account? Sign in"}
        </button>
      </form>
    </div>
  );
}