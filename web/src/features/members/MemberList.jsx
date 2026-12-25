import Avatar, { presenceOf } from "../../components/Avatar";
import { IconPhone, IconUserPlus } from "../../components/icons";

// Everyone in the group, beside a channel: online first, then offline. Clicking
// a friend opens your direct messages with them. It stays mounted while closed,
// so it can slide in and out and the conversation resizes along with it.
export default function MemberList({
  open,
  me,
  friends,
  channels,
  rosters,
  callChannel,
  connected,
  onOpenDM,
  onInvite,
}) {
  // person id -> name of the channel they are in a call in
  const calls = new Map();
  for (const ch of channels) {
    const place = ch.kind === "dm" ? "In a call" : `In #${ch.name}`;
    for (const p of rosters[ch.id] || []) calls.set(p.id, place);
    if (ch.id === callChannel) calls.set(me.id, place);
  }

  const byName = (a, b) => a.name.localeCompare(b.name);
  const people = [...friends].sort(byName);
  const online = people.filter((f) => f.online);
  const offline = people.filter((f) => !f.online);
  const self = { ...me, online: connected, self: true };

  const row = (p) => {
    const presence = presenceOf(p);
    const call = calls.get(p.id);
    const note = call || (presence === "relink" ? "Exchange codes again" : "");
    const body = (
      <>
        <Avatar id={p.id} name={p.name} presence={presence} />
        <span className="flex-1 leading-tight">
          <span className="block truncate text-sm">
            {p.name}
            {p.self && <span className="text-soft"> (you)</span>}
          </span>
          {note && (
            <span className={"mt-0.5 flex items-center gap-1 text-xs " + (call ? "text-ok" : "text-warn")}>
              {call && <IconPhone className="h-3 w-3 shrink-0" />}
              <span className="truncate">{note}</span>
            </span>
          )}
        </span>
      </>
    );
    const cls =
      "flex min-h-10 w-full items-center gap-3 rounded-lg px-2 py-1 text-left " +
      (presence === "online" ? "text-ink" : "text-soft");
    return (
      <li key={p.id}>
        {p.self ? (
          <div className={cls}>{body}</div>
        ) : (
          <button
            onClick={() => onOpenDM(p)}
            title={`Message ${p.name}`}
            className={cls + " transition-colors hover:bg-hover"}
          >
            {body}
          </button>
        )}
      </li>
    );
  };

  const group = (title, list) =>
    list.length > 0 && (
      <section className="mb-6">
        <h2 className="label mb-1 px-2">
          {title} <span className="font-normal">{list.length}</span>
        </h2>
        <ul className="grid gap-0.5">{list.map(row)}</ul>
      </section>
    );

  return (
    <div
      inert={!open}
      className={
        "hidden shrink-0 overflow-hidden transition-[width,visibility] duration-260 ease-in-out lg:block " +
        (open ? "w-60" : "invisible w-0")
      }
    >
      <aside
        aria-label="Members"
        className={
          "flex h-full w-60 flex-col border-l border-line transition-opacity duration-200 " + (open ? "" : "opacity-0")
        }
      >
        <div className="flex-1 overflow-y-auto px-2 py-4">
          {group("Online", connected ? [self, ...online] : online)}
          {group("Offline", connected ? offline : [...offline, self])}
        </div>
        <div className="p-3">
          <button onClick={onInvite} className="btn w-full">
            <IconUserPlus className="h-4 w-4" />
            Invite a friend
          </button>
        </div>
      </aside>
    </div>
  );
}
