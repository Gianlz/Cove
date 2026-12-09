import { useState } from "react";
import { IconDownload, IconFileText } from "./icons";

function fmtTime(ms) {
  return new Date(ms).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
}

function fmtSize(bytes) {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  if (bytes < 1024 * 1024 * 1024) return `${(bytes / 1024 / 1024).toFixed(1)} MB`;
  return `${(bytes / 1024 / 1024 / 1024).toFixed(1)} GB`;
}

// Blobs live on the node that uploaded them: our own copy is served by this
// node (relative URL), anyone else's is fetched from their announce address.
function blobUrl(blob, myAnnounce) {
  return blob.origin && blob.origin !== myAnnounce
    ? `http://${blob.origin}/blobs/${blob.id}`
    : `/blobs/${blob.id}`;
}

export default function Message({ msg, announce, grouped, onOpenLightbox }) {
  const [imgFailed, setImgFailed] = useState(false);
  const blob = msg.blob;
  const url = blob ? blobUrl(blob, announce) : null;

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
          <div className="whitespace-pre-wrap break-words leading-relaxed text-txt">{msg.body}</div>
        )}

        {msg.kind === "image" && blob && (
          <div>
            {msg.body && <div className="mb-2 whitespace-pre-wrap break-words leading-relaxed text-txt">{msg.body}</div>}
            {imgFailed ? (
              <div className="max-w-md rounded-xl border border-line bg-card px-3 py-2 text-xs text-mute">
                Image unavailable — the bytes live on {blob.origin || "the sender's"} node. Ask them to come online,
                then reload.
              </div>
            ) : (
              <img
                src={url}
                alt={blob.name}
                onError={() => setImgFailed(true)}
                onClick={() => onOpenLightbox(url)}
                className="max-h-80 max-w-full cursor-zoom-in rounded-xl ring-1 ring-white/10 transition hover:ring-white/20"
              />
            )}
          </div>
        )}

        {msg.kind === "file" && blob && (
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
                href={url}
                download={blob.name}
                title={blob.origin !== announce ? `Served by ${blob.origin}` : undefined}
                className="flex h-8 shrink-0 items-center gap-2 rounded-lg bg-txt px-3 font-ui text-xs font-semibold text-deep transition hover:bg-bright"
              >
                <IconDownload className="h-4 w-4" />
                Download
              </a>
            </div>
            {blob.origin !== announce && (
              <div className="mt-2 border-t border-white/[0.06] pt-2 text-xs text-mute">
                Served by {blob.origin} — available while their node is online.
              </div>
            )}
          </div>
        )}
      </div>
    </div>
  );
}