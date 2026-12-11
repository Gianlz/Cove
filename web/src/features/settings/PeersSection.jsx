import { useState } from "react";
import { IconPlus, IconRadar, IconX } from "../../components/icons";
import { SECTION } from "./styles";

// Friends list with remove, add-by-address, and tailnet scan.
export default function PeersSection({ friends, onScan, onAddFriend, onRemoveFriend }) {
  const [peerAddr, setPeerAddr] = useState("");
  const [peerErr, setPeerErr] = useState("");
  const [peerBusy, setPeerBusy] = useState(false);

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

  return (
    <section>
      <div className={SECTION}>Peers</div>
      <div className="flex flex-col gap-1">
        {friends.length === 0 && (
          <p className="py-1 text-xs text-faint">No friends yet — scan the tailnet or add one by address.</p>
        )}
        {friends.map((f) => (
          <div key={f.id} className="flex items-center gap-2">
            <span className={"h-2 w-2 shrink-0 rounded-full " + (f.online ? "bg-ok" : "bg-line")} />
            <span className="truncate text-sm text-dim">{f.name}</span>
            <span className="truncate font-ui text-xs text-faint">{f.addr}</span>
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
            value={peerAddr}
            onChange={(e) => setPeerAddr(e.target.value)}
            placeholder="friend's tailnet hostname"
            aria-label="Friend address"
            className="h-8 min-w-0 flex-1 rounded-lg border border-line bg-pop px-2 text-sm text-txt outline-none transition-colors duration-200 placeholder:text-mute focus:border-[rgba(232,232,230,0.35)]"
          />
          <button
            onClick={() =>
              peerAddr.trim() &&
              peerAction(async () => {
                await onAddFriend(peerAddr.trim());
                setPeerAddr("");
              })
            }
            disabled={peerBusy || !peerAddr.trim()}
            title="Add friend by address"
            aria-label="Add friend by address"
            className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg text-mute transition hover:bg-white/[0.06] hover:text-bright disabled:cursor-not-allowed disabled:opacity-50"
          >
            <IconPlus className="h-4 w-4" />
          </button>
          <button
            onClick={() => peerAction(onScan)}
            disabled={peerBusy}
            title="Scan the tailnet for cove nodes"
            aria-label="Scan the tailnet for cove nodes"
            className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg text-mute transition hover:bg-white/[0.06] hover:text-bright disabled:cursor-not-allowed disabled:opacity-50"
          >
            <IconRadar className="h-4 w-4" />
          </button>
        </div>
        {peerErr && <p className="mt-1 text-xs text-bad">{peerErr}</p>}
      </div>
    </section>
  );
}
