// Accessible on/off switch row.
export default function Toggle({ on, onClick, label }) {
  return (
    <button
      role="switch"
      aria-checked={on}
      onClick={onClick}
      className="flex w-full items-center justify-between gap-4 py-1 text-left"
    >
      <span className="text-sm text-dim">{label}</span>
      <span
        className={
          "relative h-6 w-10 shrink-0 rounded-full transition-colors duration-200 " + (on ? "bg-ok/60" : "bg-line")
        }
      >
        <span
          className={
            "absolute left-1 top-1 h-4 w-4 rounded-full bg-bright transition-transform duration-200 " +
            (on ? "translate-x-4" : "")
          }
        />
      </span>
    </button>
  );
}
