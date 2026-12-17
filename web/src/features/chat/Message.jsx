import { useState } from "react";
import { IconDownload, IconFileText } from "../../components/icons";
import LinkedText from "./LinkedText";

function fmtTime(ms) {
  return new Date(ms).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
}

export function fmtSize(bytes) {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  if (bytes < 1024 * 1024 * 1024) return `${(bytes / 1024 / 1024).toFixed(1)} MB`;
  return `${(bytes / 1024 / 1024 / 1024).toFixed(1)} GB`;
}

export default function Message({ msg, isOwn, grouped, onOpenLightbox }) {
  const [failedURL, setFailedURL] = useState(null);
  const [loaded, setLoaded] = useState(false);
  const blob = msg.blob;
  // own files come from this node; friends' files are fetched by this node
  // from the sender over the encrypted peer link
  const remote = !isOwn && !!blob;
  const url = remote ? `/attachments/${msg.id}/${blob.id}` : `/blobs/${blob?.id}`;
  const image =
    msg.kind === "image" &&
    ["image/png", "image/jpeg", "image/gif", "image/webp", "image/bmp", "image/x-icon"].includes(blob?.mime);

  return (
    <div className={"msg-in group relative flex gap-3 " + (grouped ? "mt-0.5" : "mt-4")}>
      <div className="relative w-10 shrink-0">
        {grouped ? (
          // timestamp fades into the avatar gutter on hover
          <span className="absolute right-0 top-1 w-10 text-right font-ui text-xs text-faint opacity-0 transition-opacity duration-150 group-hover:opacity-100">
            {fmtTime(msg.created_at)}
          </span>
        ) : (
          <div className="flex h-10 w-10 items-center justify-center rounded-full bg-line font-ui text-sm font-bold text-dim">
            {(msg.sender_name || "?")[0].toUpperCase()}
          </div>
        )}
      </div>
      <div className="min-w-0 flex-1">
        {!grouped && (
          <div className="mb-0.5 flex items-baseline gap-2">
            <span className="font-semibold text-bright">{msg.sender_name}</span>
            <span className="font-ui text-xs text-mute">{fmtTime(msg.created_at)}</span>
          </div>
        )}

        {msg.kind === "text" && (
          <div className="whitespace-pre-wrap break-words leading-relaxed text-txt">
            <LinkedText text={msg.body} />
          </div>
        )}

        {image && (
          <div>
            {msg.body && (
              <div className="mb-2 whitespace-pre-wrap break-words leading-relaxed text-txt">
                <LinkedText text={msg.body} />
              </div>
            )}
            {failedURL === url ? (
              <div className="max-w-md rounded-xl border border-line bg-card px-3 py-2 text-xs text-mute">
                Image unavailable.{" "}
                <button
                  className="underline hover:text-bright"
                  onClick={() => {
                    setFailedURL(null);
                    setLoaded(false);
                  }}
                >
                  Try again
                </button>
              </div>
            ) : (
              <>
                {/* pulsing well until the bytes land (peers may proxy the fetch) */}
                {!loaded && <div className="pulse-soft h-48 w-72 max-w-full rounded-xl bg-card ring-1 ring-white/10" />}
                <img
                  src={url}
                  alt={blob.name}
                  onError={() => setFailedURL(url)}
                  onLoad={() => setLoaded(true)}
                  onClick={() => onOpenLightbox(url, blob.name)}
                  className={
                    "max-h-80 max-w-full cursor-zoom-in rounded-xl ring-1 ring-white/10 transition hover:ring-white/20 " +
                    (loaded ? "fade-in" : "hidden")
                  }
                />
              </>
            )}
          </div>
        )}

        {!image && blob && (
          <>
            {msg.body && (
              <div className="mb-2 whitespace-pre-wrap break-words leading-relaxed text-txt">
                <LinkedText text={msg.body} />
              </div>
            )}
            <div className="max-w-md rounded-xl border border-line bg-card p-3">
              <div className="flex items-center gap-2">
                <span className="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg bg-pop text-dim">
                  <IconFileText className="h-5 w-5" />
                </span>
                <div className="min-w-0">
                  <div className="truncate font-medium text-bright">{blob.name}</div>
                  <div className="font-ui text-xs text-mute">{fmtSize(blob.size)}</div>
                </div>
                <div className="flex-1" />
                <a
                  href={`${url}?name=${encodeURIComponent(blob.name)}`}
                  download={blob.name}
                  className="flex h-8 shrink-0 items-center gap-2 rounded-lg bg-txt px-3 font-ui text-xs font-semibold text-deep transition hover:bg-bright"
                >
                  <IconDownload className="h-4 w-4" />
                  Download
                </a>
              </div>
              {remote && (
                <div className="mt-2 border-t border-white/[0.06] pt-2 text-xs text-mute">
                  Available while {msg.sender_name}'s node is online.
                </div>
              )}
            </div>
          </>
        )}
      </div>
    </div>
  );
}
