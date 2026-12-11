import { IconFileText, IconX } from "../../components/icons";
import { fmtSize } from "./Message";

// Queued attachments above the composer, with upload progress and retry state.
export default function AttachmentTray({ pending, uploading, upload, uploadFailed, onRemove }) {
  return (
    <div className="mb-2 flex flex-wrap gap-2">
      {pending.map((entry, i) => {
        const active = uploading && upload?.idx === i;
        const failed = uploadFailed && !uploading && i === 0;
        const removeBtn = (
          <button
            onClick={() => onRemove(i)}
            disabled={uploading}
            aria-label={`Remove ${entry.file.name}`}
            className="absolute right-1 top-1 flex h-6 w-6 items-center justify-center rounded-full bg-deep/80 text-mute transition hover:text-bright disabled:cursor-not-allowed disabled:opacity-40"
          >
            <IconX className="h-3 w-3" />
          </button>
        );
        return entry.preview ? (
          <div
            key={i}
            title={failed ? "Upload failed — press Retry" : entry.file.name}
            className={
              "pop-in relative h-20 w-20 overflow-hidden rounded-xl ring-1 transition " +
              (failed ? "ring-bad/70" : active ? "ring-ok/60" : "ring-line hover:ring-white/20")
            }
          >
            <img
              src={entry.preview}
              alt={entry.file.name}
              className={"h-full w-full object-cover " + (active ? "opacity-50" : "")}
            />
            {active && (
              <div className="absolute inset-0 flex flex-col items-center justify-center gap-2 bg-deep/60">
                <span className="font-ui text-xs font-semibold text-bright">{upload.pct}%</span>
                <div className="mx-2 h-1 overflow-hidden rounded-full bg-white/15">
                  <div
                    className="h-full rounded-full bg-ok transition-[width] duration-150"
                    style={{ width: `${upload.pct}%` }}
                  />
                </div>
              </div>
            )}
            {failed && (
              <div className="absolute inset-x-0 bottom-0 bg-bad/85 py-0.5 text-center font-ui text-xs font-semibold text-deep">
                failed
              </div>
            )}
            {removeBtn}
          </div>
        ) : (
          <div
            key={i}
            title={failed ? "Upload failed — press Retry" : entry.file.name}
            className={
              "pop-in relative flex h-20 w-52 flex-col justify-center gap-1 overflow-hidden rounded-xl border bg-pop px-3 transition " +
              (failed ? "border-bad/70" : active ? "border-ok/50" : "border-line")
            }
          >
            <div className="flex items-center gap-2 pr-6">
              <IconFileText className="h-4 w-4 shrink-0 text-mute" />
              <span className="truncate text-sm text-bright">{entry.file.name}</span>
            </div>
            <span className="font-ui text-xs text-mute">
              {active ? `${upload.pct}% uploaded` : failed ? "Upload failed — press Retry" : fmtSize(entry.file.size)}
            </span>
            {active && (
              <div className="absolute inset-x-0 bottom-0 h-1 bg-white/10">
                <div
                  className="h-full rounded-full bg-ok transition-[width] duration-150"
                  style={{ width: `${upload.pct}%` }}
                />
              </div>
            )}
            {removeBtn}
          </div>
        );
      })}
    </div>
  );
}
