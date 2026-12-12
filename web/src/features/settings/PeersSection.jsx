import { useEffect, useState } from "react";
import { IconPlus, IconX } from "../../components/icons";
import { getContact, rotateContact } from "../../lib/api";
import { SECTION } from "./styles";

// Friends list with remove, add-by-contact-code, and this node's own code.
export default function PeersSection({ friends, onAddFriend, onRemoveFriend }) {
  const [code, setCode] = useState("");
  const [peerErr, setPeerErr] = useState("");
  const [peerBusy, setPeerBusy] = useState(false);
  const [contact, setContact] = useState("");
  const [copied, setCopied] = useState(false);

  useEffect(() => {
    getContact()
      .then((c) => setContact(c.code))
      .catch((e) => setPeerErr(e.message));
  }, []);

  async function peerAction(fn) {
    setPeerBusy(true);
    setPeerErr("");
    try {
      await fn();
    } catch (e) {
      setPeerErr(e.message);
    } finally {
      setPeerBusy(false);
    }
  }

  async function copyContact() {
    try {
      await navigator.clipboard.writeText(contact);
      setCopied(true);
      setTimeout(() => setCopied(false), 1500);
    } catch (e) {
      setPeerErr(e.message);
    }
  }

  function newCode() {
    if (!window.confirm("Replace your invite code? Old codes stop working for new joiners; current friends stay connected.")) return;
    peerAction(async () => {
      const c = await rotateContact();
      setContact(c.code);
    });
  }

  return (
    <section>
      <div className={SECTION}>Peers</div>
      <div className="flex flex-col gap-1">
        {friends.length === 0 && (
          <p className="py-1 text-xs text-faint">No friends yet — share your invite code, or paste a friend's to join.</p>
        )}
        {friends.map((f) => (
          <div key={f.id} className="flex items-center gap-2">
            <span className={"h-2 w-2 shrink-0 rounded-full " + (f.online ? "bg-ok" : "bg-line")} />
            <span className="truncate text-sm text-dim">{f.name}</span>
            {f.needs_relink === true && (
              <span className="shrink-0 rounded border border-warn/30 bg-warn/10 px-1.5 text-[10px] text-warn">
                re-link needed
              </span>
            )}
            <div className="flex-1" />
            <button
              onClick={() => peerAction(() => onRemoveFriend(f.id))}
              disabled={peerBusy}
              title={`Remove ${f.name}`}
              aria-label={`Remove ${f.name}`}
              className="flex h-6 w-6 shrink-0 items-center justify-center rounded text-mute transition hover:text-bad disabled:opacity-50"
            >
              <IconX className="h-4 w-4" />
            </button>
          </div>
        ))}

        <div className="mt-2 flex items-center gap-2">
          <input
            value={contact}
            readOnly
            onFocus={(e) => e.target.select()}
            aria-label="Your invite code"
            className="h-8 min-w-0 flex-1 rounded-lg border border-line bg-pop px-2 font-ui text-xs text-txt outline-none"
          />
          <button
            onClick={copyContact}
            disabled={!contact}
            className="h-8 shrink-0 rounded-lg px-2 font-ui text-xs text-mute transition hover:bg-white/[0.06] hover:text-bright disabled:cursor-not-allowed disabled:opacity-50"
          >
            {copied ? "Copied" : "Copy"}
          </button>
        </div>
        <div className="mt-1 flex items-center gap-2">
          <button
            onClick={newCode}
            disabled={peerBusy}
            title="Revoke the old code: anyone who only has the old one can no longer join"
            className="h-6 shrink-0 rounded-lg px-2 font-ui text-xs text-mute transition hover:bg-white/[0.06] hover:text-bright disabled:cursor-not-allowed disabled:opacity-50"
          >
            New code
          </button>
        </div>

        <div className="mt-2 flex items-center gap-2">
          <input
            value={code}
            onChange={(e) => setCode(e.target.value)}
            placeholder="Paste a friend's invite code to join"
            aria-label="Friend's invite code"
            className="h-8 min-w-0 flex-1 rounded-lg border border-line bg-pop px-2 text-sm text-txt outline-none transition-colors duration-200 placeholder:text-mute focus:border-[rgba(232,232,230,0.35)]"
          />
          <button
            onClick={() =>
              code.trim() &&
              peerAction(async () => {
                await onAddFriend(code.trim());
                setCode("");
              })
            }
            disabled={peerBusy || !code.trim()}
            title="Add friend"
            aria-label="Add friend"
            className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg text-mute transition hover:bg-white/[0.06] hover:text-bright disabled:cursor-not-allowed disabled:opacity-50"
          >
            <IconPlus className="h-4 w-4" />
          </button>
        </div>
        <p className="mt-1 text-xs text-faint">
          Send your code to a friend: when they paste it they join you and get all your friends, nothing to add on your
          side. To join someone, paste their code here. (IPv6 required.)
        </p>
        {peerErr && <p className="mt-1 text-xs text-bad">{peerErr}</p>}
      </div>
    </section>
  );
}
