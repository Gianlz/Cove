import Avatar, { presenceOf } from "../../components/Avatar";
import { IconHash, IconPhone, IconPlus, IconSearch, IconSettings } from "../../components/icons";
import { Fold } from "../../components/Leave";
import { Wordmark } from "../../components/screens";

const ROW =
  "flex min-h-9 w-full items-center gap-2.5 rounded-lg px-2 py-1 text-left text-sm transition-colors max-md:min-h-12 ";

export const PALETTE_KEY = /Mac|iPhone|iPad/.test(navigator.platform) ? "⌘K" : "Ctrl K";

export default function Sidebar({
  me,
  channels,
  friends,
  active,
  connected,
  unread = {},
  rosters,
  callChannel,
  onSelect,
  onCreateChannel,
  onOpenDM,
  onOpenPalette,
  onOpenSettings,
}) {
  const textChannels = channels.filter((c) => c.kind === "text");
  const dms = channels.filter((c) => c.kind === "dm");
  const dmPartnerIds = new Set(dms.map((c) => c.peer?.id).filter(Boolean));
  const others = friends.filter((f) => !dmPartnerIds.has(f.id));

  const row = (ch) => {
    const dm = ch.kind === "dm";
    const friend = dm ? friends.find((f) => f.id === ch.peer?.id) : null;
    const name = dm ? friend?.name || ch.peer?.name || ch.name || "dm" : ch.name;
    const count = unread[ch.id] || 0;
    const current = active?.id === ch.id;
    const inCall = [...(callChannel === ch.id ? [me] : []), ...(rosters[ch.id] || [])];
    return (
      <div key={ch.id}>
        <button
          onClick={() => onSelect(ch)}
          aria-current={current ? "true" : undefined}
          className={
            ROW +
            (current
              ? "bg-pick text-ink"
              : "hover:bg-hover hover:text-ink " + (count ? "font-semibold text-ink" : "text-soft"))
          }
        >
          {dm ? (
            <Avatar id={ch.peer?.id} name={name} presence={presenceOf(friend)} />
          ) : (
            <IconHash className="mx-0.5 h-4 w-4 shrink-0 text-soft" />
          )}
          <span className="flex-1 truncate">{name}</span>
          {inCall.length > 0 && <IconPhone className="h-3.5 w-3.5 shrink-0 text-ok" />}
          {count > 0 && (
            <span
              key={count}
              className="min-w-5 shrink-0 animate-pop rounded-full bg-bad px-1.5 text-center font-ui text-xs font-bold leading-5 text-[#240f0f]"
            >
              {count}
              <span className="sr-only"> unread</span>
            </span>
          )}
        </button>
        {/* who is in this chat's call */}
        <Fold>
          {inCall.length > 0 && (
            <ul aria-label={`In the call in ${name}`} className="ml-4 grid border-l border-line py-1 pl-4">
              {inCall.map((p) => (
                <li key={p.id} className="flex h-7 animate-rise items-center gap-2 text-sm text-soft">
                  <Avatar id={p.id} name={p.name} size="sm" />
                  <span className="truncate">{p.name}</span>
                </li>
              ))}
            </ul>
          )}
        </Fold>
      </div>
    );
  };

  return (
    <nav
      aria-label="Chats"
      className={
        "flex w-60 shrink-0 flex-col max-md:w-full max-md:animate-slide-back " + (active ? "max-md:hidden" : "")
      }
    >
      <div className="flex h-16 shrink-0 items-center justify-between px-4">
        <Wordmark />
        <button onClick={onCreateChannel} title="Create channel" aria-label="Create channel" className="icon-btn -mr-2">
          <IconPlus className="h-4 w-4" />
        </button>
      </div>

      <div className="px-2 pb-2">
        <button
          onClick={onOpenPalette}
          className="flex h-9 w-full items-center gap-2 rounded-lg border border-line bg-ground px-2.5 text-sm text-soft transition-colors hover:border-edge hover:text-ink"
        >
          <IconSearch className="h-4 w-4 shrink-0" />
          <span className="flex-1 text-left">Jump to…</span>
          <span className="kbd max-md:hidden">{PALETTE_KEY}</span>
        </button>
      </div>

      {/* the call panel sits over the end of this list, so leave room for it */}
      <div className={"flex-1 overflow-y-auto px-2 pt-3 " + (callChannel ? "pb-40" : "pb-4")}>
        <h2 className="label mb-1 px-2">Channels</h2>
        <div className="grid gap-0.5">{textChannels.map(row)}</div>

        {dms.length + others.length > 0 && <h2 className="label mb-1 mt-6 px-2">Direct messages</h2>}
        <div className="grid gap-0.5">
          {dms.map(row)}
          {/* friends you haven't written to yet: opening one starts the chat */}
          {others.map((f) => (
            <button key={f.id} onClick={() => onOpenDM(f)} className={ROW + "text-soft hover:bg-hover hover:text-ink"}>
              <Avatar id={f.id} name={f.name} presence={presenceOf(f)} />
              <span className="truncate">{f.name}</span>
            </button>
          ))}
        </div>
      </div>

      <div className="p-2">
        <div className="flex h-14 items-center gap-3 rounded-xl border border-line bg-ground pl-3 pr-2">
          <Avatar id={me.id} name={me.name} presence={connected ? "online" : "offline"} />
          <div className="flex-1 leading-tight">
            <div className="truncate text-sm font-medium text-ink">{me.name}</div>
            <div role="status" className={"mt-0.5 truncate text-xs " + (connected ? "text-soft" : "text-warn")}>
              {connected ? "Online" : "Reconnecting…"}
            </div>
          </div>
          <button onClick={onOpenSettings} title="Settings" aria-label="Settings" className="icon-btn group">
            <IconSettings className="h-4 w-4 transition-transform duration-300 ease-snap group-hover:rotate-45" />
          </button>
        </div>
      </div>
    </nav>
  );
}
