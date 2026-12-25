import { useState } from "react";
import { IconDownload, IconFileText, IconVolume } from "../../components/icons";
import { canPreview, fmtSize, mediaKind } from "./attachments";

function Details({ blob }) {
  return (
    <div className="min-w-0 flex-1">
      <div className="truncate text-sm font-medium text-ink">{blob.name}</div>
      <div className="font-ui text-xs text-soft">{fmtSize(blob.size)}</div>
    </div>
  );
}

// Anything sent that is not a picture: video and audio play in place, PDF and
// text open in a preview, the rest is a card to download.
export default function Attachment({ blob, url, remote, senderName, onOpenLightbox }) {
  const [failed, setFailed] = useState(false);
  const [soundOnly, setSoundOnly] = useState(false);
  const type = mediaKind(blob.mime);
  const kind = type === "video" && soundOnly ? "audio" : type;
  // ?name= makes the server send a download instead of something to show
  const downloadURL = `${url}?name=${encodeURIComponent(blob.name)}`;

  if (kind === "video" && !failed) {
    return (
      <div className="mt-1 w-fit max-w-full overflow-hidden rounded-xl border border-line bg-field">
        {/* #t shows the first frame in Safari, which otherwise stays blank */}
        <video
          src={`${url}#t=0.001`}
          controls
          controlsList="nodownload"
          playsInline
          preload="metadata"
          aria-label={`Video ${blob.name}`}
          // an MP4 can hold sound alone, or a picture this browser can't decode
          onLoadedMetadata={(e) => !e.currentTarget.videoWidth && setSoundOnly(true)}
          onError={() => setFailed(true)}
          className="mx-auto max-h-80 min-w-72 max-w-full bg-black"
        />
        {/* w-0 min-w-full: a long name must not make the card wider than the video */}
        <div className="flex w-0 min-w-full items-center gap-3 py-1.5 pl-3 pr-1.5">
          <Details blob={blob} />
          <a
            href={downloadURL}
            download={blob.name}
            title="Download"
            aria-label={`Download ${blob.name}`}
            className="icon-btn"
          >
            <IconDownload className="h-4 w-4" />
          </a>
        </div>
      </div>
    );
  }

  const Icon = kind === "audio" ? IconVolume : IconFileText;
  return (
    <div className="mt-1 max-w-md rounded-xl border border-line bg-field p-3">
      <div className="flex items-center gap-3">
        <span className="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg bg-ground text-soft">
          <Icon className="h-5 w-5" />
        </span>
        <Details blob={blob} />
        {canPreview(kind) && (
          <button
            onClick={() => onOpenLightbox({ url, name: blob.name, kind, mime: blob.mime, size: blob.size })}
            aria-label={`Preview ${blob.name}`}
            className="btn btn-sm"
          >
            Preview
          </button>
        )}
        <a href={downloadURL} download={blob.name} className="btn btn-sm">
          <IconDownload className="h-4 w-4" />
          Download
        </a>
      </div>
      {kind === "audio" && !failed && (
        <audio
          src={url}
          controls
          controlsList="nodownload"
          preload="metadata"
          aria-label={`Audio ${blob.name}`}
          onError={() => setFailed(true)}
          className="mt-3 h-10 w-full"
        />
      )}
      {failed && (
        <p className="mt-2 text-xs text-soft">
          {remote
            ? `Can't play this. ${senderName}'s node may be offline, or your browser doesn't support the format.`
            : "Can't play this. Your browser may not support the format."}{" "}
          <button className="underline underline-offset-3" onClick={() => setFailed(false)}>
            Try again
          </button>
        </p>
      )}
      {remote && !failed && <p className="mt-2 text-xs text-soft">Available while {senderName}'s node is online.</p>}
    </div>
  );
}
