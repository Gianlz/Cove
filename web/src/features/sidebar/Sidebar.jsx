import { IconHash, IconPlus, IconSettings } from "../../components/icons";

const SECTION = "px-2 font-ui text-xs font-semibold uppercase tracking-widest text-mute";

const STATUS = {
  online: { cls: "bg-ok", label: "online — in cove" },
  relink: { cls: "bg-warn", label: "re-link needed: exchange contact codes again" },
  offline: { cls: "bg-mute", label: "offline" },
};

// Discord-style presence: a dot cut into the avatar's bottom-right corner.
// ring-deep punches it out of the avatar so it reads as an overlay.
const StatusBadge = ({ friend }) => {
  const s = !friend ? STATUS.offline : friend.online ? STATUS.online : friend.needs_relink ? STATUS.relink : STATUS.offline;
  return (
    <span title={s.label} className={"absolute bottom-0 right-0 h-2 w-2 rounded-full ring-2 ring-deep " + s.cls} />
  );
};

export default function Sidebar({
  me,
  channels,
  friends,
  active,
  connected,
  unread = {},
  onSelect,
  onCreateChannel,
  onOpenDM,
  onOpenSettings,
}) {
  const textChannels = channels.filter((c) => c.kind === "text");
  const dms = channels.filter((c) => c.kind === "dm");
  const dmPartnerIds = new Set(dms.map((c) => c.peer?.id).filter(Boolean));
  const others = friends.filter((f) => !dmPartnerIds.has(f.id));

  const row = (ch) => {
    const friend = ch.kind === "dm" ? friends.find((f) => f.id === ch.peer?.id) : null;
    const name = ch.kind === "dm" ? friend?.name || ch.peer?.name || ch.name || "dm" : ch.name;
    const count = unread[ch.id] || 0;
    return (
      <button
        key={ch.id}
        onClick={() => onSelect(ch)}
        aria-current={active?.id === ch.id ? "true" : undefined}
        className={
          "flex w-full items-center gap-2 rounded-lg px-2 py-2 text-left text-sm transition-colors duration-150 " +
          (active?.id === ch.id
            ? "bg-[rgba(232,232,230,0.12)] text-bright"
            : (count ? "font-semibold text-bright" : "text-mute") + " hover:bg-white/[0.06] hover:text-dim")
        }
      >
        {ch.kind === "dm" ? (
          <span className="relative flex h-6 w-6 shrink-0 items-center justify-center rounded-full bg-line font-ui text-xs font-bold text-dim">
            {name[0].toUpperCase()}
            <StatusBadge friend={friend} />
          </span>
        ) : (
          <IconHash className="h-4 w-4 shrink-0 text-faint" />
        )}
        <span className="truncate">{name}</span>
        {count > 0 && (
          <span className="ml-auto shrink-0 rounded-full bg-bad px-1.5 font-ui text-[11px] font-bold leading-5 text-deep">
            <span aria-hidden="true">+{count}</span>
            <span className="sr-only">{count} unread</span>
          </span>
        )}
      </button>
    );
  };

  return (
    <nav className="flex w-60 shrink-0 flex-col border-r border-white/[0.06] bg-deep">
      <div className="flex items-center justify-between border-b border-white/[0.06] px-4 py-3">
        <span className="font-ui text-base font-bold tracking-tight text-bright">
          cove<span className="text-ok">.</span>
        </span>
        <span
          title={connected ? "connected" : "disconnected — reconnecting…"}
          className={"h-2 w-2 rounded-full " + (connected ? "pulse-soft bg-ok" : "bg-bad")}
        />
      </div>

      <div className="flex-1 overflow-y-auto px-2 py-4">
        <div className="mb-2 flex items-center justify-between pr-2">
          <span className={SECTION}>Channels</span>
          <button
            onClick={onCreateChannel}
            title="Create channel"
            aria-label="Create channel"
            className="flex h-6 w-6 items-center justify-center rounded text-mute transition hover:bg-white/[0.08] hover:text-bright"
          >
            <IconPlus className="h-4 w-4" />
          </button>
        </div>
        <div className="flex flex-col gap-0.5">{textChannels.map(row)}</div>

        <div className={SECTION + " mb-2 mt-6"}>Direct messages</div>
        <div className="flex flex-col gap-0.5">{dms.map(row)}</div>

        {others.length > 0 && (
          <>
            <div className={SECTION + " mb-2 mt-6"}>Start a DM</div>
            <div className="flex flex-col gap-0.5">
              {others.map((f) => (
                <button
                  key={f.id}
                  onClick={() => onOpenDM(f)}
                  className="flex w-full items-center gap-2 rounded-lg px-2 py-2 text-left text-sm text-mute transition-colors duration-150 hover:bg-white/[0.06] hover:text-dim"
                >
                  <span className="relative flex h-6 w-6 shrink-0 items-center justify-center rounded-full bg-line font-ui text-xs font-bold text-dim">
                    {f.name[0].toUpperCase()}
                    <StatusBadge friend={f} />
                  </span>
                  <span className="truncate">{f.name}</span>
                </button>
              ))}
            </div>
          </>
        )}
      </div>

      <div className="flex items-center justify-between gap-2 border-t border-white/[0.06] bg-pop px-3 py-2">
        <div className="flex min-w-0 items-center gap-2">
          <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-full bg-line font-ui text-sm font-bold text-dim">
            {me.name[0].toUpperCase()}
          </span>
          <span className="truncate text-sm font-medium text-txt">{me.name}</span>
        </div>
        <button
          onClick={onOpenSettings}
          title="Settings"
          aria-label="Settings"
          className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg text-mute transition hover:bg-white/[0.08] hover:text-bright"
        >
          <IconSettings className="h-4 w-4" />
        </button>
      </div>
    </nav>
  );
}
