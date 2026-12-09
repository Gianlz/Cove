import { IconHash, IconPlus, IconPower, IconSettings } from "./icons";

const SECTION = "px-2 font-ui text-xs font-semibold uppercase tracking-widest text-mute";

export default function Sidebar({
  me,
  channels,
  users,
  active,
  connected,
  onSelect,
  onCreateChannel,
  onOpenDM,
  onOpenSettings,
  onLogout,
}) {
  const textChannels = channels.filter((c) => c.kind === "text");
  const dms = channels.filter((c) => c.kind === "dm");
  const dmPartnerIds = new Set(dms.map((c) => c.peer?.id).filter(Boolean));
  const others = users.filter((u) => u.id !== me.id && !dmPartnerIds.has(u.id));

  const row = (ch) => (
    <button
      key={ch.id}
      onClick={() => onSelect(ch)}
      aria-current={active?.id === ch.id ? "true" : undefined}
      className={
        "flex w-full items-center gap-2 rounded-lg px-2 py-2 text-left text-sm transition-colors duration-150 " +
        (active?.id === ch.id
          ? "bg-[rgba(232,232,230,0.12)] text-bright"
          : "text-mute hover:bg-white/[0.06] hover:text-dim")
      }
    >
      {ch.kind === "dm" ? (
        <span className="flex h-6 w-6 shrink-0 items-center justify-center rounded-full bg-line font-ui text-xs font-bold text-dim">
          {(ch.peer?.username || "?")[0].toUpperCase()}
        </span>
      ) : (
        <IconHash className="h-4 w-4 shrink-0 text-faint" />
      )}
      <span className="truncate">{ch.kind === "dm" ? ch.peer?.username || "dm" : ch.name}</span>
    </button>
  );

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
              {others.map((u) => (
                <button
                  key={u.id}
                  onClick={() => onOpenDM(u)}
                  className="flex w-full items-center gap-2 rounded-lg px-2 py-2 text-left text-sm text-mute transition-colors duration-150 hover:bg-white/[0.06] hover:text-dim"
                >
                  <span className="flex h-6 w-6 shrink-0 items-center justify-center rounded-full bg-line font-ui text-xs font-bold text-dim">
                    {u.username[0].toUpperCase()}
                  </span>
                  <span className="truncate">{u.username}</span>
                </button>
              ))}
            </div>
          </>
        )}
      </div>

      <div className="flex items-center justify-between gap-2 border-t border-white/[0.06] bg-pop px-3 py-2">
        <div className="flex min-w-0 items-center gap-2">
          <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-full bg-line font-ui text-sm font-bold text-dim">
            {me.username[0].toUpperCase()}
          </span>
          <span className="truncate text-sm font-medium text-txt">{me.username}</span>
        </div>
        <div className="flex shrink-0 items-center gap-2">
          <button
            onClick={onOpenSettings}
            title="Audio & video settings"
            aria-label="Audio & video settings"
            className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg text-mute transition hover:bg-white/[0.08] hover:text-bright"
          >
            <IconSettings className="h-4 w-4" />
          </button>
          <button
            onClick={onLogout}
            title="Log out"
            aria-label="Log out"
            className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg text-mute transition hover:bg-white/[0.08] hover:text-bad"
          >
            <IconPower className="h-4 w-4" />
          </button>
        </div>
      </div>
    </nav>
  );
}