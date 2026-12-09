import { useEffect } from "react";

export default function Lightbox({ url, onClose }) {
  useEffect(() => {
    const onKey = (e) => e.key === "Escape" && onClose();
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose]);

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
    </div>
  );
}