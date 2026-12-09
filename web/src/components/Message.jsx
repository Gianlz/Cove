import { useState } from "react";

function fmtTime(ms) {
  return new Date(ms).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
}

function fmtSize(bytes) {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / 1024 / 1024).toFixed(1)} MB`;
}

const STATUS_STYLE = {
  pending: "bg-yellow-500/15 text-yellow-400",
  received: "bg-green-500/15 text-green-400",
  expired: "bg-zinc-500/15 text-zinc-400",
  failed: "bg-red-500/15 text-red-400",
};

export default function Message({ msg, me, grouped, onOpenLightbox }) {
  const [copied, setCopied] = useState(false);
  const mine = msg.user_id === me.id;

  function copyCode() {
    navigator.clipboard.writeText(`croc ${msg.transfer.code}`);
    setCopied(true);
    setTimeout(() => setCopied(false), 1500);
  }

  return (
    <div className={"flex gap-3 " + (grouped ? "mt-0.5" : "mt-4")}>
      <div className="w-10 shrink-0">
        {!grouped && (
          <div className="flex h-10 w-10 items-center justify-center rounded-full bg-[#5865f2] font-bold text-white">
            {msg.username[0].toUpperCase()}
          </div>
        )}
      </div>
      <div className="min-w-0 flex-1">
        {!grouped && (
          <div className="mb-0.5 flex items-baseline gap-2">
            <span className={"font-medium " + (mine ? "text-[#c9cdfb]" : "text-white")}>
              {msg.username}
            </span>
            <span className="text-xs text-zinc-500">{fmtTime(msg.created_at)}</span>
          </div>
        )}

        {msg.kind === "text" && (
          <div className="whitespace-pre-wrap break-words text-[#dbdee1]">{msg.body}</div>
        )}

        {msg.kind === "image" && msg.upload && (
          <div>
            {msg.body && <div className="mb-1 whitespace-pre-wrap break-words text-[#dbdee1]">{msg.body}</div>}
            <img
              src={msg.upload.url}
              alt={msg.upload.name}
              onClick={() => onOpenLightbox(msg.upload.url)}
              className="max-h-80 max-w-full cursor-zoom-in rounded-lg"
            />
          </div>
        )}

        {msg.kind === "file" && msg.upload && (
          <div className="max-w-md rounded-lg bg-[#2b2d31] p-3">
            <div className="flex items-center gap-2">
              <span className="text-2xl">📄</span>
              <div className="min-w-0">
                <div className="truncate font-medium text-white">{msg.upload.name}</div>
                <div className="text-xs text-zinc-500">{fmtSize(msg.upload.size)}</div>
              </div>
              <div className="flex-1" />
              <a
                href={msg.upload.url}
                download={msg.upload.name}
                className="rounded bg-[#5865f2] px-2.5 py-1 text-xs font-medium text-white hover:bg-[#4752c4]"
              >
                Download
              </a>
            </div>
            {msg.transfer && (
              <div className="mt-2 border-t border-white/5 pt-2 text-xs">
                <div className="flex items-center gap-2">
                  <span className="text-zinc-400">
                    Fast transfer:{" "}
                    <code className="rounded bg-black/30 px-1.5 py-0.5 font-mono text-zinc-200">
                      croc {msg.transfer.code}
                    </code>
                  </span>
                  <button
                    onClick={copyCode}
                    className="text-zinc-400 hover:text-white"
                    title="Copy receive command"
                  >
                    {copied ? "✓" : "⧉"}
                  </button>
                  <span
                    className={
                      "ml-auto rounded-full px-2 py-0.5 " + (STATUS_STYLE[msg.transfer.status] || STATUS_STYLE.pending)
                    }
                  >
                    {msg.transfer.status}
                  </span>
                </div>
                <div className="mt-1 text-zinc-500">
                  Friends run <code className="font-mono">croc {msg.transfer.code}</code> in a terminal
                  (requires <a href="https://getcroc.com" target="_blank" rel="noreferrer" className="text-[#00a8fc] hover:underline">croc</a>)
                  {msg.transfer.status === "received" && " — transfer complete ✓"}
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