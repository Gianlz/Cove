import { IconVolume, IconVolumeOff } from "../../components/icons";

// Per-peer volume popover anchored under a tile's speaker button; clicking
// anywhere else (or Escape) closes it.
export default function VolumePopover({ peer, rect, anchor, muted, volume, onToggleMute, onVolume, onClose }) {
  return (
    <>
      <div className="fixed inset-0 z-40" onClick={onClose} />
      <div
        onKeyDown={(e) => {
          if (e.key === "Escape") {
            onClose();
            anchor.trigger.focus();
          }
        }}
        className="pop-in fixed z-50 w-52 space-y-2 rounded-xl border border-line bg-pop/95 px-3 py-2 shadow-[0_18px_40px_rgba(0,0,0,0.5)] backdrop-blur-md"
        style={{
          left: Math.max(8, Math.min(rect.right - 208, window.innerWidth - 216)),
          ...(rect.bottom + 84 <= window.innerHeight
            ? { top: rect.bottom + 4 }
            : { bottom: window.innerHeight - rect.top + 4 }),
        }}
      >
        <button
          autoFocus
          onClick={() => onToggleMute()}
          aria-label={muted ? `Unmute ${peer.name}` : `Mute ${peer.name}`}
          className="flex w-full items-center gap-2 rounded-md px-1 py-1.5 text-left font-ui text-xs text-bright hover:bg-white/[0.08]"
        >
          {muted ? <IconVolumeOff className="h-4 w-4 text-bad" /> : <IconVolume className="h-4 w-4 text-mute" />}
          {muted ? "Unmute" : "Mute"}
        </button>
        <div className="flex items-center gap-2">
          <input
            type="range"
            min="0"
            max="2"
            step="0.05"
            value={volume}
            onChange={(e) => onVolume(Number(e.target.value))}
            aria-label={`Volume for ${peer.name}`}
            className="min-w-0 flex-1 accent-ok"
          />
          <span className="w-10 shrink-0 text-right font-ui text-xs text-dim">{Math.round(volume * 100)}%</span>
        </div>
      </div>
    </>
  );
}
