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

// Draggable control dock: call title, status/errors, and the control buttons.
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
  return (
    <div
      ref={dockRef}
      className="fade-in fixed bottom-4 left-64 z-40 w-80 rounded-xl border border-line bg-card/95 p-3 shadow-[0_18px_40px_rgba(0,0,0,0.4)] backdrop-blur-md"
      style={dockPos ? { left: dockPos.x, top: dockPos.y, bottom: "auto" } : undefined}
    >
      <div
        onPointerDown={onDragStart}
        title="Drag to move the dock"
        className="mb-3 flex cursor-grab touch-none select-none items-center gap-2 active:cursor-grabbing"
      >
        <span className={"h-2 w-2 shrink-0 rounded-full " + (ready ? "pulse-soft bg-ok" : "bg-warn")} />
        <span className="truncate font-ui text-xs font-semibold uppercase tracking-widest text-bright">
          {channel.kind === "dm" ? "DM call" : "#" + channel.name}
        </span>
        <div className="flex-1" />
        <span className="shrink-0 font-ui text-xs text-mute">{total} total</span>
      </div>

      {err && (
        <div className="mb-3 rounded-lg border border-bad/25 bg-bad/10 px-3 py-2 font-ui text-xs text-bad" role="alert">
          {err}
        </div>
      )}
      {!ready && !err && (
        <div className="mb-3 flex items-center gap-2 rounded-lg border border-warn/20 bg-warn/10 px-3 py-2 font-ui text-xs text-warn">
          <span className="pulse-soft h-2 w-2 shrink-0 rounded-full bg-warn" />
          waiting for microphone…
        </div>
      )}

      <div className="flex justify-center">
        <div className="flex items-center gap-1 rounded-full border border-white/[0.08] bg-pop/90 p-1">
          <button
            onClick={onToggleMic}
            title={micOn ? "Mute microphone" : "Unmute microphone"}
            aria-label={micOn ? "Mute microphone" : "Unmute microphone"}
            className={
              "flex h-10 w-10 items-center justify-center rounded-full transition-all duration-200 active:scale-95 " +
              (micOn ? "text-dim hover:bg-white/[0.08] hover:text-bright" : "bg-bad/15 text-bad hover:bg-bad/25")
            }
          >
            {micOn ? <IconMic className="h-5 w-5" /> : <IconMicOff className="h-5 w-5" />}
          </button>
          <button
            onClick={onToggleMuteAll}
            title={allMuted ? "Unmute everyone" : "Mute everyone"}
            aria-label={allMuted ? "Unmute everyone" : "Mute everyone"}
            className={
              "flex h-10 w-10 items-center justify-center rounded-full transition-all duration-200 active:scale-95 " +
              (allMuted ? "bg-bad/15 text-bad hover:bg-bad/25" : "text-dim hover:bg-white/[0.08] hover:text-bright")
            }
          >
            {allMuted ? <IconVolumeOff className="h-5 w-5" /> : <IconVolume className="h-5 w-5" />}
          </button>
          <button
            onClick={onToggleVideo}
            title={camOn ? "Turn camera off" : "Turn camera on"}
            aria-label={camOn ? "Turn camera off" : "Turn camera on"}
            className={
              "flex h-10 w-10 items-center justify-center rounded-full transition-all duration-200 active:scale-95 " +
              (camOn ? "bg-line text-bright hover:bg-white/[0.1]" : "text-mute hover:bg-white/[0.06] hover:text-dim")
            }
          >
            {camOn ? <IconVideo className="h-5 w-5" /> : <IconVideoOff className="h-5 w-5" />}
          </button>
          <button
            onClick={onToggleScreen}
            title={sharing ? "Stop screen share" : "Share screen"}
            aria-label={sharing ? "Stop screen share" : "Share screen"}
            className={
              "flex h-10 w-10 items-center justify-center rounded-full transition-all duration-200 active:scale-95 " +
              (sharing ? "bg-ok/15 text-ok hover:bg-ok/25" : "text-mute hover:bg-white/[0.06] hover:text-dim")
            }
          >
            <IconMonitor className="h-5 w-5" />
          </button>
          <button
            onClick={onLeave}
            title="Leave call"
            aria-label="Leave call"
            className="flex h-10 w-10 items-center justify-center rounded-full bg-bad text-deep transition-all duration-200 hover:opacity-85 active:scale-95"
          >
            <IconPhoneOff className="h-5 w-5" />
          </button>
        </div>
      </div>
    </div>
  );
}
