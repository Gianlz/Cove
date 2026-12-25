import { useEffect, useState } from "react";
import { IconDownload, IconX } from "../../components/icons";
import Modal from "../../components/Modal";
import { fmtSize } from "./attachments";

const TEXT_LIMIT = 256 * 1024; // enough to read, never enough to freeze the tab

function decode(bytes, mime) {
  const charset = /charset=([\w-]+)/i.exec(mime || "")?.[1] || "utf-8";
  // stream: a character cut in half at the limit is dropped, not garbled
  try {
    return new TextDecoder(charset).decode(bytes, { stream: true });
  } catch {
    return new TextDecoder().decode(bytes, { stream: true });
  }
}

// The start of a text file, always as plain text: HTML and SVG show their source.
function TextPreview({ url, mime, size }) {
  const [text, setText] = useState(null);
  const [error, setError] = useState(null);

  useEffect(() => {
    const abort = new AbortController();
    (async () => {
      try {
        const res = await fetch(url, { headers: { Range: `bytes=0-${TEXT_LIMIT - 1}` }, signal: abort.signal });
        if (!res.ok) throw new Error((await res.text()).trim() || `error ${res.status}`);
        setText(decode(await res.arrayBuffer(), mime));
      } catch (err) {
        if (!abort.signal.aborted) setError(err.message);
      }
    })();
    return () => abort.abort();
  }, [url, mime]);

  if (error)
    return (
      <p role="alert" className="notice m-5 mt-0">
        Couldn't open this file: {error}
      </p>
    );
  if (text === null)
    return (
      <p role="status" className="animate-breathe p-5 pt-0 text-sm text-soft">
        Loading…
      </p>
    );
  return (
    <>
      <pre
        tabIndex={0}
        className="min-h-0 flex-1 overflow-auto whitespace-pre-wrap break-words border-t border-line bg-ground p-5 font-ui text-[13px] leading-6"
      >
        {text || "This file is empty."}
      </pre>
      {size > TEXT_LIMIT && (
        <p className="shrink-0 border-t border-line px-5 py-2 text-xs text-soft">
          Showing the first {fmtSize(TEXT_LIMIT)} of {fmtSize(size)}. Download the file to see the rest.
        </p>
      )}
    </>
  );
}

const LABELS = { image: "Image preview", pdf: "PDF preview", text: "Text preview" };

export default function Lightbox({ url, name, kind = "image", mime, size, onClose }) {
  // ?name= flips the server into Content-Disposition: attachment
  const downloadURL = `${url}?name=${encodeURIComponent(name || kind)}`;

  return (
    <Modal label={LABELS[kind]} onClose={onClose} className="max-h-[92vh] max-w-[92vw]">
      <div className={"flex max-h-[92vh] flex-col " + (kind === "image" ? "" : "w-[min(60rem,92vw)]")}>
        <div className="flex h-14 shrink-0 items-center gap-2 pl-5 pr-3">
          <span className="flex-1 truncate text-sm text-ink">{name}</span>
          <a href={downloadURL} download={name || kind} className="btn btn-sm">
            <IconDownload className="h-3.5 w-3.5" />
            Download
          </a>
          <button data-autofocus onClick={onClose} aria-label="Close" className="icon-btn">
            <IconX className="h-4 w-4" />
          </button>
        </div>
        {kind === "image" && <img src={url} alt={name || ""} className="min-h-0 max-w-full object-contain" />}
        {kind === "pdf" && <iframe src={url} title={name} className="h-[85vh] min-h-0 w-full border-0" />}
        {kind === "text" && <TextPreview url={downloadURL} mime={mime} size={size} />}
      </div>
    </Modal>
  );
}
