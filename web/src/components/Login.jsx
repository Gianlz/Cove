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
    "w-full rounded bg-[#1e1f22] px-3 py-2 text-zinc-100 outline-none placeholder-zinc-500 focus:ring-2 focus:ring-[#5865f2]";

  return (
    <div className="flex h-full items-center justify-center bg-[#1e1f22]">
      <form onSubmit={submit} className="w-96 rounded-lg bg-[#2b2d31] p-8 shadow-xl">
        <h1 className="mb-1 text-2xl font-bold text-white">
          {mode === "login" ? "Welcome back" : "Join cove"}
        </h1>
        <p className="mb-6 text-sm text-zinc-400">
          {mode === "login" ? "Sign in to your server." : "You need an invite code from a member."}
        </p>
        <div className="mb-4 flex flex-col gap-1">
          <label className="text-xs font-bold tracking-wide text-zinc-300">USERNAME</label>
          <input className={input} value={username} onChange={(e) => setUsername(e.target.value)} autoFocus required />
        </div>
        <div className="mb-4 flex flex-col gap-1">
          <label className="text-xs font-bold tracking-wide text-zinc-300">PASSWORD</label>
          <input
            className={input}
            type="password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            required
          />
        </div>
        {mode === "register" && (
          <div className="mb-4 flex flex-col gap-1">
            <label className="text-xs font-bold tracking-wide text-zinc-300">INVITE CODE</label>
            <input className={input} value={invite} onChange={(e) => setInvite(e.target.value)} required />
          </div>
        )}
        {error && <div className="mb-4 rounded bg-red-500/10 px-3 py-2 text-sm text-red-400">{error}</div>}
        <button
          type="submit"
          disabled={busy}
          className="w-full rounded bg-[#5865f2] py-2.5 font-medium text-white transition hover:bg-[#4752c4] disabled:opacity-50"
        >
          {busy ? "…" : mode === "login" ? "Sign In" : "Create Account"}
        </button>
        <button
          type="button"
          onClick={() => {
            setMode(mode === "login" ? "register" : "login");
            setError("");
          }}
          className="mt-4 w-full text-center text-sm text-[#00a8fc] hover:underline"
        >
          {mode === "login" ? "Need an account? Register" : "Already have an account? Sign in"}
        </button>
      </form>
    </div>
  );
}