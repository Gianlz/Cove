import { useEffect } from "react";
import { IconDownload } from "../../components/icons";

export default function Lightbox({ url, name, onClose }) {
  useEffect(() => {
    const onKey = (e) => e.key === "Escape" && onClose();
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose]);

  // ?name= flips the server into Content-Disposition: attachment
  const downloadURL = `${url}${url.includes("?") ? "&" : "?"}name=${encodeURIComponent(name || "image")}`;

  return (
    <div
      className="fade-in fixed inset-0 z-50 flex items-center justify-center bg-deep/95 p-6 backdrop-blur-sm"
      onClick={onClose}
      role="dialog"
      aria-label="Image preview"
    >
      <img
        src={url}
        alt=""
        className="pop-in max-h-full max-w-full rounded-xl object-contain shadow-[0_18px_40px_rgba(0,0,0,0.5)] ring-1 ring-white/10"
      />
      <a
        href={downloadURL}
        download={name || "image"}
        onClick={(e) => e.stopPropagation()}
        title="Download image"
        aria-label="Download image"
        className="pop-in absolute right-6 top-6 flex h-10 w-10 items-center justify-center rounded-full bg-card/90 text-dim ring-1 ring-white/10 transition hover:bg-pop hover:text-bright"
      >
        <IconDownload className="h-5 w-5" />
      </a>
    </div>
  );
}
