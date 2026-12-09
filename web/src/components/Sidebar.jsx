export default function Sidebar({
  me,
  channels,
  users,
  active,
  connected,
  onSelect,
  onCreateChannel,
  onOpenDM,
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
      className={
        "flex w-full items-center gap-2 rounded px-2 py-1.5 text-left " +
        (active?.id === ch.id
          ? "bg-[#404249] text-white"
          : "text-zinc-400 hover:bg-[#35373c] hover:text-zinc-200")
      }
    >
      {ch.kind === "dm" ? (
        <span className="flex h-6 w-6 items-center justify-center rounded-full bg-[#5865f2] text-xs font-bold text-white">
          {(ch.peer?.username || "?")[0].toUpperCase()}
        </span>
      ) : (
        <span className="text-lg text-zinc-500">#</span>
      )}
      <span className="truncate">{ch.kind === "dm" ? ch.peer?.username || "dm" : ch.name}</span>
    </button>
  );

  return (
    <nav className="flex w-60 shrink-0 flex-col bg-[#2b2d31]">
      <div className="flex items-center justify-between px-4 py-3 shadow">
        <span className="font-bold text-white">cove</span>
        <span
          title={connected ? "connected" : "disconnected — reconnecting…"}
          className={"h-2.5 w-2.5 rounded-full " + (connected ? "bg-green-500" : "bg-red-500")}
        />
      </div>

      <div className="flex-1 overflow-y-auto px-2 py-4">
        <div className="mb-1 flex items-center justify-between px-2">
          <span className="text-xs font-bold tracking-wide text-zinc-400">CHANNELS</span>
          <button
            onClick={onCreateChannel}
            title="Create channel"
            className="text-lg leading-none text-zinc-400 hover:text-white"
          >
            +
          </button>
        </div>
        <div className="flex flex-col gap-0.5">{textChannels.map(row)}</div>

        <div className="mb-1 mt-6 px-2 text-xs font-bold tracking-wide text-zinc-400">DIRECT MESSAGES</div>
        <div className="flex flex-col gap-0.5">{dms.map(row)}</div>

        {others.length > 0 && (
          <>
            <div className="mb-1 mt-6 px-2 text-xs font-bold tracking-wide text-zinc-400">START A DM</div>
            <div className="flex flex-col gap-0.5">
              {others.map((u) => (
                <button
                  key={u.id}
                  onClick={() => onOpenDM(u)}
                  className="flex w-full items-center gap-2 rounded px-2 py-1.5 text-left text-zinc-400 hover:bg-[#35373c] hover:text-zinc-200"
                >
                  <span className="flex h-6 w-6 items-center justify-center rounded-full bg-zinc-600 text-xs font-bold text-white">
                    {u.username[0].toUpperCase()}
                  </span>
                  <span className="truncate">{u.username}</span>
                </button>
              ))}
            </div>
          </>
        )}
      </div>

      <div className="flex items-center justify-between bg-[#232428] px-3 py-2">
        <div className="flex min-w-0 items-center gap-2">
          <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-full bg-[#5865f2] text-sm font-bold text-white">
            {me.username[0].toUpperCase()}
          </span>
          <span className="truncate text-sm font-medium text-white">{me.username}</span>
        </div>
        <button onClick={onLogout} title="Log out" className="text-zinc-400 hover:text-white">
          ⏻
        </button>
      </div>
    </nav>
  );
}