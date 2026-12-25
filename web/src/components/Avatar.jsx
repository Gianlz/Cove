// A person's initial on their own quiet tint. The tint comes from their id, so
// the same friend looks the same in every list, message and call.
const TINTS = 6;

const SIZES = {
  sm: "h-5 w-5 text-[10px]",
  md: "h-7 w-7 text-xs",
  lg: "h-10 w-10 text-base",
  xl: "h-18 w-18 text-3xl",
};

export const PRESENCE = {
  online: { dot: "bg-ok", label: "online" },
  relink: { dot: "bg-warn", label: "exchange invite codes again" },
  offline: { dot: "border-2 border-soft bg-side", label: "offline" },
};

export const presenceOf = (friend) => (friend?.online ? "online" : friend?.needs_relink ? "relink" : "offline");

export function tintOf(id) {
  let hash = 0;
  for (const c of String(id)) hash = (hash * 31 + c.charCodeAt(0)) >>> 0;
  return `tint-${hash % TINTS}`;
}

export default function Avatar({ id, name, size = "md", presence, className = "" }) {
  const status = PRESENCE[presence];
  return (
    <span
      className={`relative flex shrink-0 select-none items-center justify-center rounded-full bg-(--well) font-ui font-bold text-(--hue) ${SIZES[size]} ${tintOf(id || name)} ${className}`}
    >
      <span aria-hidden="true">{(Array.from(name || "?")[0] || "?").toUpperCase()}</span>
      {status && (
        <span
          title={status.label}
          className={"absolute -bottom-0.5 -right-0.5 h-2.5 w-2.5 rounded-full ring-2 ring-side " + status.dot}
        >
          <span className="sr-only">{status.label}</span>
        </span>
      )}
    </span>
  );
}
