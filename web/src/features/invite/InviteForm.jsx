import { useEffect, useState } from "react";
import ConfirmButton from "../../components/ConfirmButton";
import { IconCheck, IconCopy } from "../../components/icons";
import { getContact, rotateContact } from "../../lib/api";
import { toast } from "../../lib/toast";

// Your invite code to send, and a field for a friend's. Used by the invite
// dialog and the Friends settings.
export default function InviteForm({ onAddFriend }) {
  const [contact, setContact] = useState("");
  const [copied, setCopied] = useState(false);
  const [code, setCode] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  async function run(fn) {
    setBusy(true);
    setError("");
    try {
      await fn();
    } catch (err) {
      setError(err.message);
    } finally {
      setBusy(false);
    }
  }

  useEffect(() => {
    getContact()
      .then((c) => setContact(c.code))
      .catch((err) => setError(err.message));
  }, []);

  const copy = () =>
    run(async () => {
      await navigator.clipboard.writeText(contact);
      setCopied(true);
      setTimeout(() => setCopied(false), 1500);
    });

  const add = (e) => {
    e.preventDefault();
    if (!code.trim()) return;
    run(async () => {
      await onAddFriend(code.trim());
      setCode("");
      toast("Friend added");
    });
  };

  return (
    <div className="grid gap-6">
      <div>
        <label htmlFor="own-code" className="label">
          Your invite code
        </label>
        <div className="mt-2 flex gap-2">
          <input
            id="own-code"
            value={contact}
            readOnly
            onFocus={(e) => e.target.select()}
            className="input font-ui text-xs"
          />
          <button type="button" onClick={copy} disabled={!contact} className="btn btn-main w-28">
            {copied ? <IconCheck className="h-4 w-4" /> : <IconCopy className="h-4 w-4" />}
            {copied ? "Copied" : "Copy"}
          </button>
        </div>
        <div className="mt-2 flex items-start justify-between gap-4">
          <p className="text-sm text-soft">
            Send it to a friend. When they paste it, they join you and meet all your friends. Only share it with people
            you want in the group.
          </p>
          <ConfirmButton
            type="button"
            disabled={busy}
            confirm="Replace code?"
            title="The old code stops working for anyone who hasn't joined yet"
            onConfirm={() => run(async () => setContact((await rotateContact()).code))}
          >
            New code
          </ConfirmButton>
        </div>
      </div>

      <form onSubmit={add}>
        <label htmlFor="friend-code" className="label">
          Join a friend
        </label>
        <div className="mt-2 flex gap-2">
          <input
            id="friend-code"
            data-autofocus
            value={code}
            onChange={(e) => setCode(e.target.value)}
            placeholder="Paste their invite code"
            autoComplete="off"
            className="input"
          />
          <button type="submit" disabled={busy || !code.trim()} className="btn w-28">
            Join
          </button>
        </div>
        <p className="mt-2 text-sm text-soft">Both of you need IPv6.</p>
      </form>

      {error && (
        <p role="alert" className="notice">
          {error}
        </p>
      )}
    </div>
  );
}
