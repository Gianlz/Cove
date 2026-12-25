import { IconFileText, IconX } from "../../components/icons";
import { fmtSize, isVideo } from "./attachments";

// Queued attachments above the composer, with upload progress and retry state.
export default function AttachmentTray({ pending, uploading, upload, uploadFailed, onRemove }) {
  return (
    <div className="mb-2 grid gap-1">
      {pending.map((entry, i) => {
        const active = uploading && upload?.idx === i;
        const failed = uploadFailed && !uploading && i === 0;
        return (
          <div
            key={i}
            className="relative flex min-h-14 items-center gap-4 overflow-hidden animate-rise rounded-xl border border-line bg-field pl-4"
          >
            {entry.preview && isVideo(entry.file) ? (
              <video
                src={`${entry.preview}#t=0.001`}
                muted
                playsInline
                preload="metadata"
                aria-hidden="true"
                className="-ml-2 h-10 w-10 shrink-0 rounded-sm bg-black object-cover"
              />
            ) : entry.preview ? (
              <img src={entry.preview} alt="" className="-ml-2 h-10 w-10 shrink-0 rounded-sm object-cover" />
            ) : (
              <IconFileText className="h-5 w-5 shrink-0 text-soft" />
            )}
            <span className="truncate text-sm text-ink">{entry.file.name}</span>
            <span className={"ml-auto shrink-0 font-ui text-xs " + (failed ? "text-bad" : "text-soft")}>
              {active ? `${upload.pct}% uploaded` : failed ? "Not sent. Press Retry." : fmtSize(entry.file.size)}
            </span>
            <button
              onClick={() => onRemove(i)}
              disabled={uploading}
              aria-label={`Remove ${entry.file.name}`}
              className="icon-btn mr-1"
            >
              <IconX className="h-4 w-4" />
            </button>
            {active && (
              <div
                className="absolute bottom-0 left-0 h-[3px] bg-ok transition-[width]"
                style={{ width: `${upload.pct}%` }}
              />
            )}
          </div>
        );
      })}
    </div>
  );
}
