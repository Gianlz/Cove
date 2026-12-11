import { IconHash, IconPhone } from "../../components/icons";

// Channel title, live call badge, and the Call / Join call button.
export default function ChatHeader({ title, isDM, callMembers, callActive, connected, inOtherCall, onJoinCall }) {
  return (
    <header className="flex items-center gap-3 border-b border-white/[0.06] bg-ink/85 px-5 py-3 backdrop-blur">
      <h2 className="flex min-w-0 items-center gap-2 truncate font-semibold text-bright">
        {!isDM && <IconHash className="h-4 w-4 shrink-0 text-mute" />}
        <span className="truncate">{title}</span>
      </h2>
      {callMembers > 0 && (
        <span className="flex shrink-0 items-center gap-1 rounded-full border border-ok/25 bg-ok/10 px-2 py-0.5 font-ui text-xs text-ok">
          <IconPhone className="h-3 w-3" />
          {callMembers} in call
        </span>
      )}
      <div className="flex-1" />
      {!callActive && (
        <button
          onClick={onJoinCall}
          disabled={!connected || inOtherCall}
          className="flex h-8 shrink-0 items-center gap-2 rounded-full border border-ok/30 px-4 font-ui text-sm text-ok transition hover:bg-ok/10 active:scale-[0.97] disabled:cursor-not-allowed disabled:opacity-40"
          title={
            inOtherCall
              ? "Leave your current call first"
              : connected
                ? "Start or join a call in this channel"
                : "Connect first"
          }
        >
          <IconPhone className="h-4 w-4" />
          {callMembers ? "Join call" : "Call"}
        </button>
      )}
    </header>
  );
}
