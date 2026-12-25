import {
  IconMic,
  IconMicOff,
  IconMonitor,
  IconPhoneOff,
  IconVideo,
  IconVideoOff,
  IconVolume,
  IconVolumeOff,
} from "../../components/icons";

// An ink button is one you changed: muted, camera on, sharing. The status line
// above says the same in words.
const Control = ({ on, label, onClick, children }) => (
  <button
    onClick={onClick}
    title={label}
    aria-label={label}
    className={
      "flex h-9 w-9 shrink-0 items-center justify-center rounded-lg transition-colors " +
      (on ? "bg-ink text-side" : "text-soft hover:bg-pick hover:text-ink")
    }
  >
    {children}
  </button>
);

// Draggable control dock, resting in the sidebar just above your own name: call title, status/errors, and the control buttons.
export default function CallDock({
  dockRef,
  dockPos,
  channel,
  total,
  ready,
  err,
  micOn,
  allMuted,
  camOn,
  sharing,
  onDragStart,
  onToggleMic,
  onToggleMuteAll,
  onToggleVideo,
  onToggleScreen,
  onLeave,
}) {
  const status = ready
    ? [micOn ? "Mic on" : "Muted", allMuted && "others muted", camOn && "camera on", sharing && "sharing"]
        .filter(Boolean)
        .join(", ")
    : "Waiting for the microphone…";

  return (
    <div
      ref={dockRef}
      className="fixed bottom-[72px] left-2 z-40 w-56 animate-rise rounded-xl border border-edge bg-field p-2 shadow-float max-md:bottom-24"
      style={dockPos ? { left: dockPos.x, top: dockPos.y, bottom: "auto" } : undefined}
    >
      <div
        onPointerDown={onDragStart}
        title="Drag to move"
        className="cursor-grab touch-none select-none px-1 active:cursor-grabbing"
      >
        <div
          className={"flex items-center gap-2 font-ui text-xs font-bold leading-6 " + (ready ? "text-ok" : "text-warn")}
        >
          <span className="h-1.5 w-1.5 shrink-0 animate-breathe rounded-full bg-current" />
          {ready ? "In call" : "Joining call"}
          <span className="ml-auto text-xs font-normal text-soft">{total === 1 ? "only you" : `${total} people`}</span>
        </div>
        <div className="truncate text-sm text-ink">{channel.kind === "dm" ? "Direct call" : "#" + channel.name}</div>
      </div>

      {err && (
        <p className="notice mt-2 text-xs!" role="alert">
          {err}
        </p>
      )}
      {!(err && !ready) && (
        <p role="status" className="truncate px-1 text-xs text-soft">
          {status}
        </p>
      )}

      <div className="mt-2 flex items-center justify-between">
        <Control on={!micOn} label={micOn ? "Mute microphone" : "Unmute microphone"} onClick={onToggleMic}>
          {micOn ? <IconMic className="h-5 w-5" /> : <IconMicOff className="h-5 w-5" />}
        </Control>
        <Control on={allMuted} label={allMuted ? "Unmute everyone" : "Mute everyone"} onClick={onToggleMuteAll}>
          {allMuted ? <IconVolumeOff className="h-5 w-5" /> : <IconVolume className="h-5 w-5" />}
        </Control>
        <Control on={camOn} label={camOn ? "Turn camera off" : "Turn camera on"} onClick={onToggleVideo}>
          {camOn ? <IconVideo className="h-5 w-5" /> : <IconVideoOff className="h-5 w-5" />}
        </Control>
        <Control on={sharing} label={sharing ? "Stop screen share" : "Share screen"} onClick={onToggleScreen}>
          <IconMonitor className="h-5 w-5" />
        </Control>
        <button
          onClick={onLeave}
          title="Leave call"
          aria-label="Leave call"
          className="flex h-9 w-10 shrink-0 items-center justify-center rounded-lg bg-bad text-[#240f0f] transition-opacity hover:opacity-85"
        >
          <IconPhoneOff className="h-5 w-5" />
        </button>
      </div>
    </div>
  );
}
