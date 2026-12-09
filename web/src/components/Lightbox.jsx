export default function Lightbox({ url, onClose }) {
  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/85 p-8"
      onClick={onClose}
    >
      <img src={url} alt="" className="max-h-full max-w-full rounded object-contain" />
    </div>
  );
}