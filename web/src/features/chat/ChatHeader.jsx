import Avatar, { PRESENCE } from "../../components/Avatar";
import { IconArrowLeft, IconHash, IconPhone, IconUsers } from "../../components/icons";

// Chat title, live call badge, the Call / Join call button, and the switch for
// the member list.
export default function ChatHeader({
  title,
  isDM,
  peerID,
  presence,
  callMembers,
  callActive,
  connected,
  inOtherCall,
  membersOpen,
  onToggleMembers,
  onBack,
  onJoinCall,
}) {
  const why = inOtherCall ? "Leave your current call first" : connected ? "" : "Waiting for the connection";
  return (
    <header className="flex h-14 shrink-0 items-center gap-3 border-b border-line pl-5 pr-3 max-md:pl-2">
      <button onClick={onBack} aria-label="Back to chats" className="icon-btn md:hidden">
        <IconArrowLeft className="h-5 w-5" />
      </button>
      {isDM ? (
        <Avatar id={peerID} name={title} />
      ) : (
        <IconHash className="-mr-1 h-4 w-4 shrink-0 text-soft max-md:hidden" />
      )}
      <h1 className="truncate font-semibold text-ink">{title}</h1>
      {isDM && (
        <span className={"shrink-0 text-sm max-md:hidden " + (presence === "online" ? "text-ok" : "text-soft")}>
          {PRESENCE[presence].label}
        </span>
      )}
      <div className="flex-1" />
      {callMembers > 0 && (
        <span className="flex shrink-0 animate-fade items-center gap-2 font-ui text-xs text-ok">
          <span className="h-1.5 w-1.5 animate-breathe rounded-full bg-ok" />
          {callMembers} in call
        </span>
      )}
      {!callActive && (
        <button
          onClick={onJoinCall}
          disabled={!connected || inOtherCall}
          className={"btn btn-sm " + (callMembers ? "btn-ok" : "")}
          title={why || undefined}
        >
          <IconPhone className="h-3.5 w-3.5" />
          {callMembers ? "Join" : "Call"}
        </button>
      )}
      {!isDM && (
        <button
          onClick={onToggleMembers}
          aria-pressed={membersOpen}
          title={membersOpen ? "Hide members" : "Show members"}
          aria-label="Member list"
          className={"icon-btn max-lg:hidden " + (membersOpen ? "text-ink" : "")}
        >
          <IconUsers className="h-4 w-4" />
        </button>
      )}
    </header>
  );
}
