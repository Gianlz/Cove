// Accessible on/off row: what it does, an optional explanation, and a switch.
export default function Toggle({ on, onClick, label, hint }) {
  return (
    <button
      role="switch"
      aria-checked={on}
      onClick={onClick}
      className="group flex w-full items-center justify-between gap-6 rounded-lg py-2.5 text-left"
    >
      <span>
        <span className="block text-sm text-ink">{label}</span>
        {hint && <span className="mt-0.5 block text-sm text-soft">{hint}</span>}
      </span>
      <span
        aria-hidden="true"
        className={"relative h-6 w-10 shrink-0 rounded-full transition-colors " + (on ? "bg-ok" : "bg-edge")}
      >
        <span
          className={
            "absolute left-1 top-1 h-4 w-4 rounded-full transition-transform duration-200 ease-snap " +
            (on ? "translate-x-4 bg-side" : "bg-text")
          }
        />
      </span>
    </button>
  );
}
