import { IconDownload, IconX } from "../../components/icons";
import Modal from "../../components/Modal";

export default function Lightbox({ url, name, onClose }) {
  // ?name= flips the server into Content-Disposition: attachment
  const downloadURL = `${url}${url.includes("?") ? "&" : "?"}name=${encodeURIComponent(name || "image")}`;

  return (
    <Modal label="Image preview" onClose={onClose} className="max-h-[92vh] max-w-[92vw]">
      <div className="flex max-h-[92vh] flex-col">
        <div className="flex h-14 shrink-0 items-center gap-2 pl-5 pr-3">
          <span className="flex-1 truncate text-sm text-ink">{name}</span>
          <a href={downloadURL} download={name || "image"} className="btn btn-sm">
            <IconDownload className="h-3.5 w-3.5" />
            Download
          </a>
          <button data-autofocus onClick={onClose} aria-label="Close" className="icon-btn">
            <IconX className="h-4 w-4" />
          </button>
        </div>
        <img src={url} alt={name || ""} className="min-h-0 max-w-full object-contain" />
      </div>
    </Modal>
  );
}
