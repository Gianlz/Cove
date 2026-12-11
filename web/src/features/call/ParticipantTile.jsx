import { IconMaximize, IconMicOff, IconMonitor, IconRestore, IconVolume, IconVolumeOff } from "../../components/icons";

// One floating participant window: draggable header, video (or initial
// avatar), and edge/corner resize zones. All state lives in CallPanel.
export default function ParticipantTile({
  g,
  isMe,
  name,
  ready,
  micOn,
  talking,
  screen,
  hasVideo,
  muted,
  volumeOpen,
  videoRef,
  onBringToFront,
  onGesture,
  onToggleMax,
  onToggleVolume,
}) {
  return (
    <div
      onPointerDownCapture={onBringToFront}
      className={
        "pop-in pointer-events-auto absolute flex flex-col overflow-hidden rounded-xl bg-card ring-1 transition-shadow duration-200 " +
        (talking
          ? "ring-2 ring-ok shadow-[0_0_0_3px_rgba(115,168,139,0.3),0_18px_40px_rgba(0,0,0,0.5)]"
          : "ring-white/10 shadow-[0_18px_40px_rgba(0,0,0,0.5)]")
      }
      style={{ left: g.x, top: g.y, width: g.w, height: g.h, zIndex: g.z }}
    >
      <div
        onPointerDown={(e) => onGesture(e, "move")}
        onDoubleClick={onToggleMax}
        title="Drag to move · double-click to maximize"
        className="flex h-8 shrink-0 cursor-grab touch-none select-none items-center gap-2 border-b border-white/[0.08] bg-pop px-2 active:cursor-grabbing"
      >
        <span
          className={
            "h-2 w-2 shrink-0 rounded-full " + (isMe && !ready ? "bg-warn" : "bg-ok") + (talking ? " pulse-soft" : "")
          }
        />
        <span className="truncate font-ui text-xs font-semibold text-bright">{name}</span>
        {isMe && !micOn && <IconMicOff className="h-3 w-3 shrink-0 text-bad" />}
        {screen && <IconMonitor className="h-3 w-3 shrink-0 text-ok" />}
        <div className="flex-1" />
        {!isMe && (
          <button
            onPointerDown={(e) => e.stopPropagation()}
            onDoubleClick={(e) => e.stopPropagation()}
            onClick={onToggleVolume}
            title={muted ? "Participant audio (muted)" : "Participant audio"}
            aria-label={muted ? `Audio for ${name} (muted)` : `Audio for ${name}`}
            aria-expanded={volumeOpen}
            className={
              "flex h-8 w-8 shrink-0 items-center justify-center rounded-lg transition hover:bg-white/[0.06] " +
              (muted ? "text-bad" : "text-mute hover:text-bright")
            }
          >
            {muted ? <IconVolumeOff className="h-4 w-4" /> : <IconVolume className="h-4 w-4" />}
          </button>
        )}
        <button
          onPointerDown={(e) => e.stopPropagation()}
          onClick={onToggleMax}
          title={g.max ? "Restore size" : "Maximize"}
          aria-label={g.max ? "Restore size" : "Maximize"}
          className="flex h-8 w-8 items-center justify-center rounded-lg text-mute transition hover:bg-white/[0.06] hover:text-bright"
        >
          {g.max ? <IconRestore className="h-4 w-4" /> : <IconMaximize className="h-4 w-4" />}
        </button>
      </div>
      <div className="relative min-h-0 flex-1 bg-deep" onDoubleClick={onToggleMax}>
        <video
          autoPlay
          playsInline
          muted
          ref={videoRef}
          className={
            "absolute inset-0 h-full w-full " +
            (screen ? "object-contain" : isMe ? "object-cover -scale-x-100" : "object-cover")
          }
        />
        {!hasVideo && (
          <div className="absolute inset-0 flex items-center justify-center bg-deep">
            <span className="flex h-12 w-12 items-center justify-center rounded-full bg-line font-ui text-lg font-bold text-dim">
              {name[0].toUpperCase()}
            </span>
          </div>
        )}
        {/* resize zones: right edge, bottom edge, corner (with a subtle grip) */}
        <div
          onPointerDown={(e) => onGesture(e, "e")}
          className="absolute inset-y-0 right-0 z-10 w-2 cursor-ew-resize touch-none"
        />
        <div
          onPointerDown={(e) => onGesture(e, "s")}
          className="absolute inset-x-0 bottom-0 z-10 h-2 cursor-ns-resize touch-none"
        />
        <div
          onPointerDown={(e) => onGesture(e, "se")}
          className="absolute bottom-0 right-0 z-20 flex h-4 w-4 cursor-nwse-resize touch-none items-end justify-end"
        >
          <span aria-hidden="true" className="m-1 h-2 w-2 border-b border-r border-white/25" />
        </div>
      </div>
    </div>
  );
}
