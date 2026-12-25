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
        className="fixed z-50 w-52 animate-pop rounded-xl border border-edge bg-field shadow-float px-3 pb-3 pt-1"
        style={{
          left: Math.max(8, Math.min(rect.right - 208, window.innerWidth - 216)),
          ...(rect.bottom + 92 <= window.innerHeight
            ? { top: rect.bottom + 4 }
            : { bottom: window.innerHeight - rect.top + 4 }),
        }}
      >
        <button
          autoFocus
          onClick={() => onToggleMute()}
          aria-label={muted ? `Unmute ${peer.name}` : `Mute ${peer.name}`}
          className="flex min-h-12 w-full items-center gap-2 rounded-lg px-2 text-left text-sm text-ink hover:bg-pick"
        >
          {muted ? <IconVolumeOff className="h-4 w-4" /> : <IconVolume className="h-4 w-4" />}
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
          <span className="w-11 shrink-0 text-right font-ui text-xs">{Math.round(volume * 100)}%</span>
        </div>
      </div>
    </>
  );
}
