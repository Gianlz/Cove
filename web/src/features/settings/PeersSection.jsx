import { useState } from "react";
import Avatar, { presenceOf } from "../../components/Avatar";
import ConfirmButton from "../../components/ConfirmButton";
import InviteForm from "../invite/InviteForm";
import { SECTION } from "./styles";

// Invite code, joining a friend, and the friends list with remove.
export default function PeersSection({ friends, onAddFriend, onRemoveFriend }) {
  const [error, setError] = useState("");

  async function remove(id) {
    setError("");
    try {
      await onRemoveFriend(id);
    } catch (err) {
      setError(err.message);
    }
  }

  return (
    <>
      <InviteForm onAddFriend={onAddFriend} />
      <section>
        <h3 className={SECTION}>Friends {friends.length > 0 && friends.length}</h3>
        {friends.length === 0 && <p className="text-sm text-soft">Nobody yet. Send your invite code to start.</p>}
        <ul className="grid gap-1">
          {friends.map((f) => (
            <li key={f.id} className="flex h-13 items-center gap-3 rounded-xl border border-line px-3">
              <Avatar id={f.id} name={f.name} presence={presenceOf(f)} />
              <span className="max-w-1/2 shrink-0 truncate text-sm text-ink">{f.name}</span>
              <span className={"flex-1 truncate text-xs " + (f.needs_relink && !f.online ? "text-warn" : "text-soft")}>
                {f.online ? "online" : f.needs_relink ? "exchange invite codes again" : "offline"}
              </span>
              <ConfirmButton aria-label={`Remove ${f.name}`} confirm="Remove friend?" onConfirm={() => remove(f.id)}>
                Remove
              </ConfirmButton>
            </li>
          ))}
        </ul>
        {error && (
          <p role="alert" className="notice mt-3">
            {error}
          </p>
        )}
      </section>
    </>
  );
}
