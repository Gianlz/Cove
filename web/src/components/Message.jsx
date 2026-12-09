import { useState } from "react";
import { IconCheck, IconCopy, IconDownload, IconFileText } from "./icons";

function fmtTime(ms) {
  return new Date(ms).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
}

function fmtSize(bytes) {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / 1024 / 1024).toFixed(1)} MB`;
}

// Medusa status semantics: warn = waiting, ok = done, bad = failed, mute = expired
const STATUS_STYLE = {
  pending: "border-warn/25 bg-warn/10 text-warn",
  received: "border-ok/25 bg-ok/10 text-ok",
  expired: "border-line bg-pop text-mute",
  failed: "border-bad/25 bg-bad/10 text-bad",
};

export default function Message({ msg, me, grouped, onOpenLightbox }) {
  const [copied, setCopied] = useState(false);

  function copyCode() {
    navigator.clipboard.writeText(`croc ${msg.transfer.code}`);
    setCopied(true);
    setTimeout(() => setCopied(false), 1500);
  }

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
            {msg.username[0].toUpperCase()}
          </div>
        )}
      </div>
      <div className="min-w-0 flex-1">
        {!grouped && (
          <div className="mb-0.5 flex items-baseline gap-2">
            <span className="font-semibold text-bright">{msg.username}</span>
            <span className="font-ui text-xs text-mute">{fmtTime(msg.created_at)}</span>
          </div>
        )}

        {msg.kind === "text" && (
          <div className="whitespace-pre-wrap break-words leading-relaxed text-txt">{msg.body}</div>
        )}

        {msg.kind === "image" && msg.upload && (
          <div>
            {msg.body && <div className="mb-2 whitespace-pre-wrap break-words leading-relaxed text-txt">{msg.body}</div>}
            <img
              src={msg.upload.url}
              alt={msg.upload.name}
              onClick={() => onOpenLightbox(msg.upload.url)}
              className="max-h-80 max-w-full cursor-zoom-in rounded-xl ring-1 ring-white/10 transition hover:ring-white/20"
            />
          </div>
        )}

        {msg.kind === "file" && msg.upload && (
          <div className="max-w-md rounded-xl border border-line bg-card p-3">
            <div className="flex items-center gap-2">
              <span className="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg bg-pop text-dim">
                <IconFileText className="h-5 w-5" />
              </span>
              <div className="min-w-0">
                <div className="truncate font-medium text-bright">{msg.upload.name}</div>
                <div className="font-ui text-xs text-mute">{fmtSize(msg.upload.size)}</div>
              </div>
              <div className="flex-1" />
              <a
                href={msg.upload.url}
                download={msg.upload.name}
                className="flex h-8 shrink-0 items-center gap-2 rounded-lg bg-txt px-3 font-ui text-xs font-semibold text-deep transition hover:bg-bright"
              >
                <IconDownload className="h-4 w-4" />
                Download
              </a>
            </div>
            {msg.transfer && (
              <div className="mt-3 border-t border-white/[0.06] pt-3 text-xs">
                <div className="flex items-center gap-2">
                  <span className="text-mute">
                    Fast transfer:{" "}
                    <code className="rounded-sm border border-line bg-deep px-2 py-0.5 font-ui text-dim">
                      croc {msg.transfer.code}
                    </code>
                  </span>
                  <button
                    onClick={copyCode}
                    className="flex h-6 w-6 items-center justify-center rounded text-mute transition hover:text-bright"
                    title="Copy receive command"
                    aria-label="Copy receive command"
                  >
                    {copied ? <IconCheck className="h-4 w-4 text-ok" /> : <IconCopy className="h-4 w-4" />}
                  </button>
                  <span
                    className={
                      "ml-auto rounded-full border px-2 py-0.5 font-ui " +
                      (STATUS_STYLE[msg.transfer.status] || STATUS_STYLE.pending)
                    }
                  >
                    {msg.transfer.status}
                  </span>
                </div>
                <div className="mt-2 text-mute">
                  Friends run <code className="font-ui">croc {msg.transfer.code}</code> in a terminal (requires{" "}
                  <a
                    href="https://getcroc.com"
                    target="_blank"
                    rel="noreferrer"
                    className="text-dim underline decoration-line underline-offset-2 transition hover:text-bright"
                  >
                    croc
                  </a>
                  )
                  {msg.transfer.status === "received" && " — transfer complete"}
                  {msg.transfer.status === "pending" && " — waiting for someone to pick it up (expires in 6h)"}
                </div>
              </div>
            )}
          </div>
        )}
      </div>
    </div>
  );
}