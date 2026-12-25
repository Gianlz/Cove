import Avatar from "../../components/Avatar";
import { IconMaximize, IconMicOff, IconMonitor, IconRestore, IconVolume, IconVolumeOff } from "../../components/icons";

// One floating participant window: draggable header, video (or initial
// avatar), and edge/corner resize zones. All state lives in CallPanel.
export default function ParticipantTile({
  g,
  isMe,
  id,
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
        "pointer-events-auto absolute flex flex-col overflow-hidden animate-pop rounded-xl border bg-side shadow-float transition-[border-color,box-shadow] duration-200 " +
        (talking ? "border-ok ring-3 ring-ok/25" : "border-edge")
      }
      style={{ left: g.x, top: g.y, width: g.w, height: g.h, zIndex: g.z }}
    >
      <div
        onPointerDown={(e) => onGesture(e, "move")}
        onDoubleClick={onToggleMax}
        title="Drag to move · double-click to maximize"
        className="flex h-8 shrink-0 cursor-grab touch-none select-none items-center gap-2 bg-field pl-3 active:cursor-grabbing"
      >
        <span className="truncate text-xs font-medium text-ink">{name}</span>
        {isMe && !micOn && <IconMicOff className="h-3 w-3 shrink-0 text-bad" />}
        <span className={"shrink-0 font-ui text-[11px] " + (talking ? "text-ok" : "text-soft")}>
          {isMe && !ready ? "connecting" : isMe && !micOn ? "muted" : talking ? "talking" : ""}
        </span>
        {screen && (
          <span className="flex shrink-0 items-center gap-1 text-xs text-ok">
            <IconMonitor className="h-3 w-3" /> sharing
          </span>
        )}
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
              "flex h-8 w-8 shrink-0 items-center justify-center rounded-sm -outline-offset-3 " +
              (muted ? "text-bad" : "text-soft hover:text-ink")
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
          className="flex h-8 w-8 shrink-0 items-center justify-center rounded-sm text-soft -outline-offset-3 hover:text-ink"
        >
          {g.max ? <IconRestore className="h-4 w-4" /> : <IconMaximize className="h-4 w-4" />}
        </button>
      </div>
      <div className="relative min-h-0 flex-1" onDoubleClick={onToggleMax}>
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
          <div className="absolute inset-0 flex items-center justify-center bg-side">
            <Avatar id={id} name={name} size="xl" />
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
          <span aria-hidden="true" className="m-1 h-2 w-2 border-b border-r border-soft" />
        </div>
      </div>
    </div>
  );
}
