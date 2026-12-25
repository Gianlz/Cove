import { useState } from "react";
import Avatar, { tintOf } from "../../components/Avatar";
import { IconCopy } from "../../components/icons";
import { toast } from "../../lib/toast";
import Attachment from "./Attachment";
import { mediaKind } from "./attachments";
import LinkedText from "./LinkedText";

function fmtTime(ms) {
  return new Date(ms).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
}

async function copyText(text) {
  try {
    await navigator.clipboard.writeText(text);
    toast("Message copied");
  } catch (err) {
    toast(`Couldn't copy: ${err.message}`, "error");
  }
}

export default function Message({ msg, isOwn, grouped, onOpenLightbox }) {
  const [failedURL, setFailedURL] = useState(null);
  const [loaded, setLoaded] = useState(false);
  const blob = msg.blob;
  // own files come from this node; friends' files are fetched by this node
  // from the sender over the encrypted peer link
  const remote = !isOwn && !!blob;
  const url = remote ? `/attachments/${msg.id}/${blob.id}` : `/blobs/${blob?.id}`;
  const image = msg.kind === "image" && mediaKind(blob?.mime) === "image";

  return (
    <div
      className={
        "group relative flex gap-4 px-5 py-0.5 transition-colors hover:bg-hover " +
        (grouped ? "" : "mt-4 ") +
        (Date.now() - msg.created_at < 4000 ? "animate-rise" : "")
      }
    >
      {msg.body && (
        <button
          onClick={() => copyText(msg.body)}
          title="Copy message"
          aria-label="Copy message"
          className="icon-btn absolute! -top-3 right-5 h-8! w-8! border border-edge bg-field! opacity-0 focus-visible:opacity-100 group-hover:opacity-100"
        >
          <IconCopy className="h-3.5 w-3.5" />
        </button>
      )}
      {/* avatar column; grouped messages show their time there on hover */}
      <div className="w-10 shrink-0">
        {grouped ? (
          <time className="block text-right font-ui text-[11px] leading-6 text-soft opacity-0 group-hover:opacity-100">
            {fmtTime(msg.created_at)}
          </time>
        ) : (
          <Avatar id={msg.sender_id} name={msg.sender_name} size="lg" className="mt-0.5" />
        )}
      </div>
      <div className="flex-1 text-body">
        {!grouped && (
          <div className="flex items-baseline gap-2">
            <span className={"truncate font-semibold text-(--hue) " + tintOf(msg.sender_id)}>{msg.sender_name}</span>
            <time className="shrink-0 font-ui text-[11px] text-soft">{fmtTime(msg.created_at)}</time>
          </div>
        )}

        {msg.kind === "text" && (
          <div className="whitespace-pre-wrap break-words">
            <LinkedText text={msg.body} />
          </div>
        )}

        {image && (
          <div>
            {msg.body && (
              <div className="mb-2 whitespace-pre-wrap break-words">
                <LinkedText text={msg.body} />
              </div>
            )}
            {failedURL === url ? (
              <div className="mt-1 max-w-md rounded-xl border border-line bg-field px-4 py-3 text-sm text-soft">
                Image unavailable.{" "}
                <button
                  className="underline underline-offset-3"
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
                {/* a grey well until the bytes land (peers may proxy the fetch) */}
                {!loaded && (
                  <div className="flex h-48 w-72 max-w-full items-center justify-center animate-breathe rounded-xl bg-field text-sm text-soft">
                    Loading image…
                  </div>
                )}
                <button
                  onClick={() => onOpenLightbox({ url, name: blob.name })}
                  aria-label={`Open image ${blob.name}`}
                  className={
                    "max-w-full mt-1 cursor-zoom-in overflow-hidden rounded-xl border border-line transition-colors hover:border-edge " +
                    (loaded ? "block" : "hidden")
                  }
                >
                  <img
                    src={url}
                    alt={blob.name}
                    onError={() => setFailedURL(url)}
                    onLoad={() => setLoaded(true)}
                    className="max-h-80 max-w-full"
                  />
                </button>
              </>
            )}
          </div>
        )}

        {!image && blob && (
          <>
            {msg.body && (
              <div className="mb-2 whitespace-pre-wrap break-words">
                <LinkedText text={msg.body} />
              </div>
            )}
            <Attachment
              blob={blob}
              url={url}
              remote={remote}
              senderName={msg.sender_name}
              onOpenLightbox={onOpenLightbox}
            />
          </>
        )}
      </div>
    </div>
  );
}
